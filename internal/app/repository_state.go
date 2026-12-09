package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/gdamore/tcell/v3"
)

type RepositoryResource uint8

const (
	RepositoryWorktree RepositoryResource = 1 << iota
	RepositoryHistory
	RepositoryCurrentChanges

	RepositoryStatus = RepositoryWorktree

	repositoryRefreshDebounce         = 150 * time.Millisecond
	repositoryStatusTimeout           = 10 * time.Second
	repositoryWatchedPollWait         = 60 * time.Second
	repositoryPathIdentityMaxAttempts = 8
)

var errRepositoryPathIdentityUnstable = errors.New("repository path identity is transiently unstable")

type repositoryStatusEntry struct {
	SourceDir   string
	Group       changesGroup
	Revision    string
	RootErr     error
	StatusErr   error
	RevisionErr error
}

type RepositoryStatusResult struct {
	Seq     uint64
	Entries []repositoryStatusEntry
}

type RepositoryIdentityResult struct {
	Seq        uint64
	FilePath   string
	Identity   scm.Identity
	Repository scm.Repository
	Err        error
}

type RepositoryInvalidationRequest struct {
	Path      string
	Resources RepositoryResource
}

type repositoryDebounceTick struct{ Gen uint64 }
type repositoryIdentityDebounceTick struct{ Gen uint64 }
type repositoryPollTick struct{ Gen uint64 }

type repositoryTimer interface {
	Stop() bool
}

type repositoryScheduler interface {
	AfterFunc(time.Duration, func()) repositoryTimer
}

type realRepositoryScheduler struct{}

func (realRepositoryScheduler) AfterFunc(d time.Duration, f func()) repositoryTimer {
	return time.AfterFunc(d, f)
}

type RepositoryState struct {
	provider     scm.Provider
	repositories map[string]scm.Repository
	changes      *ChangesPanel
	explorer     *NavigationPanel
	dirs         []string
	poster       eventPoster

	scheduler       repositoryScheduler
	readStatus      func(context.Context, []string, uint64) *RepositoryStatusResult
	onStatusWarning func(root, warning string)
	readIdentity    func(context.Context, string, uint64) *RepositoryIdentityResult
	pathIdentity    func(string) (string, error)
	debounceWait    time.Duration
	pollWait        time.Duration
	statusWait      time.Duration
	worktreeWatched bool

	started bool
	closed  bool
	visible bool
	dirty   RepositoryResource

	requested    uint64
	inFlight     bool
	refreshAgain bool
	statusCancel context.CancelFunc

	debounceTimer         repositoryTimer
	debounceGen           uint64
	identityDebounceTimer repositoryTimer
	identityDebounceGen   uint64
	pollTimer             repositoryTimer
	pollGen               uint64

	lastGroups    map[string]changesGroup
	lastRevisions map[string]string
	lastRoots     map[string]string
	identities    map[string]scm.Identity

	activeFile     string
	activeRoot     string
	activeLabel    string
	identitySeq    uint64
	identityCancel context.CancelFunc

	currentRoot               string
	currentTabID              string
	currentEpoch              uint64
	currentRequest            uint64
	currentInFlightRequest    uint64
	currentInFlightIdentity   [32]byte
	currentInFlight           bool
	currentRefreshAgain       bool
	currentDirty              bool
	currentCancel             context.CancelFunc
	currentAppliedFingerprint string
	currentInputs             map[string]currentChangesInput
	currentInputReady         bool
	readCurrentChanges        func(context.Context, repositorySource, string, string, uint64, uint64, []scm.Change) *CurrentChangesResult
	currentChangesHandler     func(*CurrentChangesResult)
}

func NewRepositoryState(changes *ChangesPanel, dirs []string) *RepositoryState {
	provider := defaultSCMProvider()
	if changes != nil {
		provider = changes.provider
	}
	return &RepositoryState{
		provider:     provider,
		repositories: make(map[string]scm.Repository),
		changes:      changes,
		dirs:         append([]string(nil), dirs...),
		scheduler:    realRepositoryScheduler{},
		readStatus: func(ctx context.Context, dirs []string, seq uint64) *RepositoryStatusResult {
			return &RepositoryStatusResult{Seq: seq, Entries: scanRepositoryStatus(ctx, provider, dirs)}
		},
		readIdentity: func(ctx context.Context, path string, seq uint64) *RepositoryIdentityResult {
			return readRepositoryIdentity(ctx, provider, path, seq)
		},
		debounceWait:       repositoryRefreshDebounce,
		pollWait:           config.DefaultGitSettings().PollDuration(),
		statusWait:         repositoryStatusTimeout,
		lastGroups:         make(map[string]changesGroup),
		lastRevisions:      make(map[string]string),
		lastRoots:          make(map[string]string),
		identities:         make(map[string]scm.Identity),
		currentInputs:      make(map[string]currentChangesInput),
		readCurrentChanges: readCurrentChanges,
	}
}

func (s *RepositoryState) SetPoster(poster eventPoster) {
	if s == nil || s.closed {
		return
	}
	s.poster = poster
}

func (s *RepositoryState) SetExplorer(explorer *NavigationPanel) {
	if s == nil {
		return
	}
	s.explorer = explorer
}

func (s *RepositoryState) Start() {
	if s == nil || s.started || s.closed {
		return
	}
	s.started = true
	s.dirty |= RepositoryHistory
	s.RefreshNow(RepositoryWorktree)
}

func (s *RepositoryState) SetDirs(dirs []string) {
	if s == nil || s.closed {
		return
	}
	identityDebouncePending := s.identityDebounceTimer != nil
	s.stopIdentityDebounce()
	s.dirs = append([]string(nil), dirs...)
	s.stopCurrentChanges()
	if s.changes != nil {
		s.changes.Dirs = append([]string(nil), dirs...)
		s.changes.multiRoot = len(dirs) > 1
		s.changes.CancelHistoryRead()
		s.changes.applyWorkingTree(nil)
		s.changes.RefreshHistory()
	}
	s.lastGroups = make(map[string]changesGroup)
	s.lastRevisions = make(map[string]string)
	s.lastRoots = make(map[string]string)
	s.currentInputs = make(map[string]currentChangesInput)
	s.dirty |= RepositoryWorktree | RepositoryHistory | RepositoryCurrentChanges
	s.stopDebounce()
	s.stopPoll()
	s.requested++
	if s.inFlight {
		s.refreshAgain = true
		if s.statusCancel != nil {
			s.statusCancel()
		}
	} else if s.started {
		s.startStatus()
	}
	if identityDebouncePending {
		s.scheduleIdentityDebounce()
	}
}

func (s *RepositoryState) SetVisible(visible bool) {
	if s == nil || s.closed || s.visible == visible {
		return
	}
	s.visible = visible
	if !visible {
		s.stopPoll()
		return
	}
	if s.dirty&RepositoryHistory != 0 {
		s.refreshHistory()
	}
	if s.dirty&RepositoryWorktree != 0 {
		s.RefreshNow(RepositoryWorktree)
		return
	}
	s.armPoll()
}

func (s *RepositoryState) SetPollInterval(interval time.Duration) {
	if s == nil || s.closed || interval <= 0 || interval == s.pollWait {
		return
	}
	s.pollWait = interval
	s.rearmPoll()
}

// SetWorktreeWatched slows the poll to a safety net while a working-tree
// watcher reports every change, and restores git.pollInterval when it cannot.
func (s *RepositoryState) SetWorktreeWatched(watched bool) {
	if s == nil || s.closed || watched == s.worktreeWatched {
		return
	}
	s.worktreeWatched = watched
	s.rearmPoll()
}

func (s *RepositoryState) rearmPoll() {
	if s.pollTimer != nil {
		s.stopPoll()
		s.armPoll()
	}
}

func (s *RepositoryState) effectivePollWait() time.Duration {
	if s.worktreeWatched {
		return max(s.pollWait, repositoryWatchedPollWait)
	}
	return s.pollWait
}

// WorktreeRoots returns the root of every known repository.
func (s *RepositoryState) WorktreeRoots() []string {
	if s == nil || s.closed {
		return nil
	}
	seen := make(map[string]bool, len(s.lastGroups)+len(s.repositories))
	var roots []string
	add := func(repo scm.Repository) {
		if repo == nil {
			return
		}
		if root := repo.Root(); root != "" && !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	for _, group := range s.lastGroups {
		add(group.Repository)
	}
	for _, repo := range s.repositories {
		add(repo)
	}
	slices.Sort(roots)
	return roots
}

func (s *RepositoryState) InvalidateAll(resources RepositoryResource) {
	if s == nil || s.closed || resources == 0 {
		return
	}
	s.dirty |= resources
	if resources&RepositoryWorktree != 0 {
		if s.poster == nil {
			s.refreshActiveIdentity()
		} else {
			s.scheduleIdentityDebounce()
		}
	}
	if resources&RepositoryWorktree != 0 && s.currentRoot != "" {
		s.dirty |= RepositoryCurrentChanges
		s.currentDirty = true
		s.currentInputReady = false
	}
	if resources&RepositoryHistory != 0 && s.visible {
		s.refreshHistory()
	}
	if resources&RepositoryWorktree == 0 {
		return
	}
	s.requested++
	if s.inFlight {
		s.refreshAgain = true
	}
	if s.poster == nil {
		if !s.inFlight {
			s.startStatus()
		}
		return
	}
	s.scheduleDebounce()
}

func (s *RepositoryState) InvalidatePath(path string, resources RepositoryResource) {
	if s == nil || s.closed || path == "" || resources == 0 {
		return
	}
	identity, err := s.resolvePathIdentity(path)
	if err != nil {
		return
	}
	for _, root := range s.repositoryIdentityRoots() {
		if pathWithin(root, identity) {
			s.InvalidateAll(resources)
			return
		}
	}
	for _, path := range s.WatchPaths() {
		metadata, err := s.resolvePathIdentity(path)
		if err == nil && metadata == identity {
			s.InvalidateAll(resources)
			return
		}
	}
}

func (s *RepositoryState) RefreshNow(resources RepositoryResource) {
	if s == nil || s.closed || resources == 0 {
		return
	}
	s.dirty |= resources
	if resources&RepositoryWorktree != 0 {
		s.stopIdentityDebounce()
		s.refreshActiveIdentity()
	}
	if resources&RepositoryWorktree != 0 && s.currentRoot != "" {
		s.dirty |= RepositoryCurrentChanges
		s.currentDirty = true
		s.currentInputReady = false
	}
	if resources&RepositoryHistory != 0 && s.visible {
		s.refreshHistory()
	}
	if resources&RepositoryWorktree == 0 {
		return
	}
	s.requested++
	s.stopDebounce()
	if s.inFlight {
		s.refreshAgain = true
		return
	}
	s.startStatus()
}

// WatchPaths returns the source-control metadata files whose modification
// signals a repository change made outside this process, so the app watcher can
// refresh status without waiting for the poll. Repositories without metadata
// support are skipped and keep the poll as their only trigger.
func (s *RepositoryState) WatchPaths() []string {
	if s == nil || s.closed {
		return nil
	}
	seen := make(map[string]bool, len(s.lastGroups)+len(s.repositories))
	var paths []string
	add := func(repo scm.Repository) {
		if repo == nil {
			return
		}
		root := repo.Root()
		if root == "" || seen[root] {
			return
		}
		seen[root] = true
		if watch, ok := repo.(scm.MetadataWatch); ok {
			paths = append(paths, watch.WatchPaths()...)
		}
	}
	for _, group := range s.lastGroups {
		add(group.Repository)
	}
	for _, repo := range s.repositories {
		add(repo)
	}
	return paths
}

func (s *RepositoryState) startStatus() {
	if s.closed || s.inFlight {
		return
	}
	s.inFlight = true
	s.refreshAgain = false
	seq := s.requested
	dirs := append([]string(nil), s.dirs...)
	read := s.readStatus
	ctx, cancel := context.WithTimeout(context.Background(), s.statusWait)
	s.statusCancel = cancel
	if s.poster == nil {
		result := read(ctx, dirs, seq)
		cancel()
		s.HandleStatus(result)
		return
	}
	poster := s.poster
	go func() {
		result := read(ctx, dirs, seq)
		cancel()
		_ = poster.PostEvent(tcell.NewEventInterrupt(result))
	}()
}

func (s *RepositoryState) HandleStatus(result *RepositoryStatusResult) {
	if s == nil || result == nil || s.closed {
		return
	}
	s.inFlight = false
	s.statusCancel = nil
	if result.Seq != s.requested {
		s.stopDebounce()
		if s.refreshAgain && s.dirty&RepositoryWorktree != 0 {
			s.startStatus()
		}
		return
	}

	selectedDir := ""
	if s.changes != nil {
		selectedDir = s.changes.selectedGroupDir()
		if selectedDir == "" && len(result.Entries) > 0 {
			selectedDir = result.Entries[0].Group.Dir
		}
	}

	groups := make([]changesGroup, 0, len(result.Entries))
	nextGroups := make(map[string]changesGroup, len(result.Entries))
	nextRevisions := make(map[string]string, len(result.Entries))
	seenGroups := make(map[string]bool, len(result.Entries))
	revisionChanged := false
	hadError := false
	currentStatusFresh := false
	currentStatusErrors := make(map[string]error)
	for _, entry := range result.Entries {
		group := entry.Group
		sourceDir := cleanAbsolutePath(entry.SourceDir)
		if sourceDir == "" {
			sourceDir = cleanAbsolutePath(group.Dir)
		}
		if entry.RootErr != nil {
			hadError = true
			if previousRoot := s.previousRootForSource(sourceDir); previousRoot != "" {
				group.Dir = previousRoot
				group.Name = filepath.Base(previousRoot)
			}
		}
		if sourceDir != "" && entry.RootErr == nil {
			s.lastRoots[sourceDir] = group.Dir
		}
		if entry.StatusErr != nil {
			hadError = true
			if previous, ok := s.lastGroups[group.Dir]; ok {
				group = previous
			}
		}
		revision := entry.Revision
		if entry.RevisionErr != nil {
			hadError = true
			revision = s.lastRevisions[group.Dir]
		}
		if seenGroups[group.Dir] {
			continue
		}
		seenGroups[group.Dir] = true
		if group.statusWarning != "" && group.statusWarning != s.lastGroups[group.Dir].statusWarning && s.onStatusWarning != nil {
			s.onStatusWarning(group.Dir, group.statusWarning)
		}
		groups = append(groups, group)
		nextGroups[group.Dir] = group
		if previous, ok := s.lastRevisions[group.Dir]; ok && group.Dir == selectedDir && previous != revision {
			revisionChanged = true
		}
		nextRevisions[group.Dir] = revision
		entryErr := errors.Join(entry.RootErr, entry.StatusErr, entry.RevisionErr)
		if entryErr != nil {
			currentStatusErrors[group.Dir] = entryErr
		}
		if group.Dir == s.currentRoot && entryErr == nil {
			s.currentInputReady = true
			currentStatusFresh = true
		}
		if entryErr == nil {
			s.currentInputs[group.Dir] = newCurrentChangesInput(revision, group.Changes)
		}
	}
	s.lastGroups = nextGroups
	s.lastRevisions = nextRevisions

	if s.changes != nil {
		s.changes.applyWorkingTree(groups)
	}
	if s.explorer != nil {
		s.explorer.ApplyGitStatus(explorerGitStyles(groups))
	}
	if !hadError {
		s.dirty &^= RepositoryWorktree
	}
	if currentErr := currentStatusErrors[s.currentRoot]; currentErr != nil {
		s.reportCurrentChangesStatusError(currentErr)
	}
	if currentStatusFresh {
		s.requestCurrentChanges()
	}
	if revisionChanged {
		s.dirty |= RepositoryHistory
	}
	if s.visible {
		if s.dirty&RepositoryHistory != 0 {
			s.refreshHistory()
		} else if s.changes != nil {
			s.changes.refreshCommitLog()
		}
		s.armPoll()
	}
}

func (s *RepositoryState) refreshHistory() {
	if s.changes != nil {
		s.changes.RefreshHistory()
	}
}

func (s *RepositoryState) HandleHistory(err error) {
	if s == nil || s.closed {
		return
	}
	if err != nil {
		s.dirty |= RepositoryHistory
		return
	}
	s.dirty &^= RepositoryHistory
}

func (s *RepositoryState) scheduleDebounce() {
	if s.poster == nil || s.closed {
		return
	}
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
	}
	s.debounceGen++
	gen := s.debounceGen
	poster := s.poster
	s.debounceTimer = s.scheduler.AfterFunc(s.debounceWait, func() {
		_ = poster.PostEvent(tcell.NewEventInterrupt(&repositoryDebounceTick{Gen: gen}))
	})
}

func (s *RepositoryState) HandleDebounce(tick *repositoryDebounceTick) {
	if s == nil || tick == nil || s.closed || tick.Gen != s.debounceGen {
		return
	}
	s.debounceTimer = nil
	if !s.inFlight && s.dirty&RepositoryWorktree != 0 {
		s.startStatus()
	}
}

func (s *RepositoryState) scheduleIdentityDebounce() {
	if s.poster == nil || s.closed || s.activeFile == "" {
		return
	}
	if s.identityDebounceTimer != nil {
		s.identityDebounceTimer.Stop()
	}
	s.identityDebounceGen++
	gen := s.identityDebounceGen
	poster := s.poster
	s.identityDebounceTimer = s.scheduler.AfterFunc(s.debounceWait, func() {
		_ = poster.PostEvent(tcell.NewEventInterrupt(&repositoryIdentityDebounceTick{Gen: gen}))
	})
}

func (s *RepositoryState) HandleIdentityDebounce(tick *repositoryIdentityDebounceTick) {
	if s == nil || tick == nil || s.closed || tick.Gen != s.identityDebounceGen {
		return
	}
	s.identityDebounceTimer = nil
	s.refreshActiveIdentity()
}

func (s *RepositoryState) armPoll() {
	if s.poster == nil || s.closed || !s.visible || s.pollTimer != nil {
		return
	}
	s.pollGen++
	gen := s.pollGen
	poster := s.poster
	s.pollTimer = s.scheduler.AfterFunc(s.effectivePollWait(), func() {
		_ = poster.PostEvent(tcell.NewEventInterrupt(&repositoryPollTick{Gen: gen}))
	})
}

func (s *RepositoryState) HandlePoll(tick *repositoryPollTick) {
	if s == nil || tick == nil || s.closed || tick.Gen != s.pollGen || !s.visible {
		return
	}
	s.pollTimer = nil
	s.RefreshNow(RepositoryWorktree)
}

func (s *RepositoryState) stopDebounce() {
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
		s.debounceTimer = nil
	}
	s.debounceGen++
}

func (s *RepositoryState) stopIdentityDebounce() {
	if s.identityDebounceTimer != nil {
		s.identityDebounceTimer.Stop()
		s.identityDebounceTimer = nil
	}
	s.identityDebounceGen++
}

func (s *RepositoryState) stopPoll() {
	if s.pollTimer != nil {
		s.pollTimer.Stop()
		s.pollTimer = nil
	}
	s.pollGen++
}

func (s *RepositoryState) Close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	s.stopCurrentChanges()
	s.stopDebounce()
	s.stopIdentityDebounce()
	s.stopPoll()
	s.requested++
	if s.statusCancel != nil {
		s.statusCancel()
		s.statusCancel = nil
	}
	if s.identityCancel != nil {
		s.identityCancel()
		s.identityCancel = nil
	}
	if s.changes != nil {
		s.changes.CancelHistoryRead()
	}
}

func scanRepositoryStatus(ctx context.Context, provider scm.Provider, dirs []string) []repositoryStatusEntry {
	dirs = expandRepositoryDirs(ctx, provider, dirs)
	entries := make([]repositoryStatusEntry, 0, len(dirs))
	seen := make(map[string]bool)
	for _, source := range dirs {
		dir := cleanAbsolutePath(source)
		repo, rootErr := provider.Discover(ctx, dir)
		if rootErr == nil {
			dir = cleanAbsolutePath(repo.Root())
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		entry := repositoryStatusEntry{SourceDir: cleanAbsolutePath(source), Group: changesGroup{Dir: dir, Name: filepath.Base(dir), Repository: repo}, RootErr: rootErr}
		if rootErr != nil {
			entry.StatusErr, entry.RevisionErr = rootErr, rootErr
		} else {
			var changes []scm.Change
			var warning string
			var err error
			if reader, ok := repo.(scm.ChangesWithWarnings); ok {
				changes, warning, err = reader.ChangesWithWarnings(ctx)
			} else {
				changes, err = repo.Changes(ctx)
			}
			entry.StatusErr = err
			if err == nil {
				entry.Group.Changes = append([]scm.Change(nil), changes...)
				entry.Group.statusWarning = warning
			}
			entry.Revision, entry.RevisionErr = repo.Revision(ctx)
		}
		entries = append(entries, entry)
	}
	return entries
}

func expandRepositoryDirs(ctx context.Context, provider scm.Provider, dirs []string) []string {
	var expanded []string
	for _, dir := range dirs {
		if ctx.Err() != nil {
			break
		}
		if _, err := provider.Discover(ctx, dir); err == nil {
			expanded = append(expanded, dir)
			continue
		}
		children, _ := os.ReadDir(dir)
		found := false
		for _, child := range children {
			if ctx.Err() != nil {
				break
			}
			if !child.IsDir() || strings.HasPrefix(child.Name(), ".") {
				continue
			}
			path := filepath.Join(dir, child.Name())
			if _, err := provider.Discover(ctx, path); err == nil {
				expanded = append(expanded, path)
				found = true
			}
		}
		if !found {
			expanded = append(expanded, dir)
		}
	}
	return expanded
}

func readRepositoryIdentity(ctx context.Context, provider scm.Provider, filePath string, seq uint64) *RepositoryIdentityResult {
	if err := ctx.Err(); err != nil {
		return &RepositoryIdentityResult{Seq: seq, FilePath: filePath, Err: err}
	}
	dir, err := repositoryDiscoveryDirectory(filePath)
	if err != nil {
		return &RepositoryIdentityResult{Seq: seq, FilePath: filePath, Err: err}
	}
	if err := ctx.Err(); err != nil {
		return &RepositoryIdentityResult{Seq: seq, FilePath: filePath, Err: err}
	}
	repo, err := provider.Discover(ctx, dir)
	if err != nil {
		return &RepositoryIdentityResult{Seq: seq, FilePath: filePath, Err: err}
	}
	identity, err := repo.Identity(ctx)
	return &RepositoryIdentityResult{Seq: seq, FilePath: filePath, Identity: identity, Repository: repo, Err: err}
}

func repositoryDiscoveryDirectory(filePath string) (string, error) {
	identity, err := resolveRepositoryPathIdentity(filePath)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(identity)
	for {
		info, statErr := os.Stat(dir)
		if statErr == nil {
			if !info.IsDir() {
				return "", errors.New("repository discovery ancestor is not a directory")
			}
			return dir, nil
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", statErr
		}
		dir = parent
	}
}

func (s *RepositoryState) SetActiveFile(filePath string) {
	if s == nil || s.closed {
		return
	}
	filePath = cleanAbsolutePath(filePath)
	if filePath == s.activeFile {
		return
	}
	s.stopIdentityDebounce()
	if s.identityCancel != nil {
		s.identityCancel()
		s.identityCancel = nil
	}
	s.identitySeq++
	s.activeFile = filePath
	s.activeRoot = ""
	s.activeLabel = ""
	if filePath == "" {
		return
	}
	if identity, ok := s.repositoryForPath(filePath); ok {
		s.activeRoot = identity.Root
		s.activeLabel = identity.Label
	}
	s.refreshActiveIdentity()
}

func (s *RepositoryState) refreshActiveIdentity() {
	if s == nil || s.closed || s.activeFile == "" {
		return
	}
	if s.identityCancel != nil {
		s.identityCancel()
		s.identityCancel = nil
	}
	s.identitySeq++
	seq := s.identitySeq
	filePath := s.activeFile
	read := s.readIdentity
	ctx, cancel := context.WithTimeout(context.Background(), s.statusWait)
	s.identityCancel = cancel
	if s.poster == nil {
		result := read(ctx, filePath, seq)
		cancel()
		s.HandleIdentity(result)
		return
	}
	poster := s.poster
	go func() {
		result := read(ctx, filePath, seq)
		cancel()
		_ = poster.PostEvent(tcell.NewEventInterrupt(result))
	}()
}

func (s *RepositoryState) HandleIdentity(result *RepositoryIdentityResult) {
	if s == nil || result == nil || s.closed || result.Seq != s.identitySeq || result.FilePath != s.activeFile {
		return
	}
	s.identityCancel = nil
	if result.Err != nil {
		return
	}
	identity := result.Identity
	identity.Root = cleanAbsolutePath(identity.Root)
	if identity.Root == "" {
		return
	}
	s.identities[identity.Root] = identity
	if result.Repository != nil {
		s.repositories[identity.Root] = result.Repository
	}
	s.activeRoot = identity.Root
	s.activeLabel = identity.Label
}

func (s *RepositoryState) ActiveRepository() (string, string) {
	if s == nil {
		return "", ""
	}
	return s.activeRoot, s.activeLabel
}

func (s *RepositoryState) RepositoryForPath(path string) (string, string) {
	identity, ok := s.repositoryForPath(path)
	if !ok {
		return "", ""
	}
	return identity.Root, identity.Label
}

func (s *RepositoryState) repositoryForPath(path string) (scm.Identity, bool) {
	if s == nil || path == "" {
		return scm.Identity{}, false
	}
	identityPath, err := s.resolvePathIdentity(path)
	if err != nil {
		return scm.Identity{}, false
	}
	best := scm.Identity{}
	for root, identity := range s.identities {
		if pathWithin(root, identityPath) && len(root) > len(best.Root) {
			best = identity
		}
	}
	return best, best.Root != ""
}

func (s *RepositoryState) previousRootForSource(source string) string {
	if root := s.lastRoots[source]; root != "" {
		return root
	}
	resolved, err := resolveRepositoryPathIdentity(source)
	if err != nil {
		resolved = source
	}
	best := ""
	for root := range s.lastGroups {
		if pathWithin(root, resolved) && len(root) > len(best) {
			best = root
		}
	}
	return best
}

func (s *RepositoryState) repositoryIdentityRoots() []string {
	roots := make([]string, 0, len(s.lastGroups)+len(s.dirs))
	seen := make(map[string]bool)
	add := func(path string) {
		identity, err := s.resolvePathIdentity(path)
		if err != nil || identity == "" || seen[identity] {
			return
		}
		seen[identity] = true
		roots = append(roots, identity)
	}
	for root := range s.lastGroups {
		add(root)
	}
	for _, root := range s.lastRoots {
		add(root)
	}
	for _, dir := range s.dirs {
		add(dir)
	}
	for root := range s.identities {
		add(root)
	}
	return roots
}

func (s *RepositoryState) resolvePathIdentity(path string) (string, error) {
	if s.pathIdentity != nil {
		return s.pathIdentity(path)
	}
	return resolveRepositoryPathIdentity(path)
}

func resolveRepositoryPathIdentity(path string) (string, error) {
	return resolveRepositoryPathIdentityWith(path, os.Lstat, filepath.EvalSymlinks)
}

func resolveRepositoryPathIdentityWith(
	path string,
	lstat func(string) (os.FileInfo, error),
	evalSymlinks func(string) (string, error),
) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)

resolve:
	for attempt := 0; attempt < repositoryPathIdentityMaxAttempts; attempt++ {
		resolved, resolveErr := stableSymlinkIdentityWith(abs, evalSymlinks)
		if resolveErr == nil {
			return resolved, nil
		}
		if _, lstatErr := lstat(abs); lstatErr == nil {
			return "", resolveErr
		} else if !errors.Is(lstatErr, os.ErrNotExist) {
			return "", lstatErr
		}
		ancestor := filepath.Dir(abs)
		for {
			resolvedAncestor, ancestorErr := stableSymlinkIdentityWith(ancestor, evalSymlinks)
			if ancestorErr == nil {
				if _, lstatErr := lstat(abs); lstatErr == nil {
					continue resolve
				} else if !errors.Is(lstatErr, os.ErrNotExist) {
					return "", lstatErr
				}
				for candidate := filepath.Dir(abs); candidate != ancestor; candidate = filepath.Dir(candidate) {
					if _, lstatErr := lstat(candidate); lstatErr == nil {
						continue resolve
					} else if !errors.Is(lstatErr, os.ErrNotExist) {
						return "", lstatErr
					}
				}
				confirmedAncestor, err := stableSymlinkIdentityWith(ancestor, evalSymlinks)
				if err != nil || confirmedAncestor != resolvedAncestor {
					return "", errors.New("repository path ancestor changed while resolving")
				}
				rel, err := filepath.Rel(ancestor, abs)
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return "", errors.New("repository path escaped its resolved ancestor")
				}
				return filepath.Join(resolvedAncestor, rel), nil
			}
			if _, lstatErr := lstat(ancestor); lstatErr == nil {
				return "", ancestorErr
			} else if !errors.Is(lstatErr, os.ErrNotExist) {
				return "", lstatErr
			}
			parent := filepath.Dir(ancestor)
			if parent == ancestor {
				return "", ancestorErr
			}
			ancestor = parent
		}
	}
	return "", fmt.Errorf("%w after %d attempts for %s", errRepositoryPathIdentityUnstable, repositoryPathIdentityMaxAttempts, abs)
}

func stableSymlinkIdentityWith(path string, evalSymlinks func(string) (string, error)) (string, error) {
	first, err := evalSymlinks(path)
	if err != nil {
		return "", err
	}
	second, err := evalSymlinks(path)
	if err != nil {
		return "", err
	}
	first = filepath.Clean(first)
	second = filepath.Clean(second)
	if first != second {
		return "", errors.New("repository path changed while resolving")
	}
	return first, nil
}

func cleanAbsolutePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return filepath.Clean(abs)
}

func pathWithin(root, path string) bool {
	root = cleanAbsolutePath(root)
	path = cleanAbsolutePath(path)
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *RepositoryState) gitRelativePath(root, path string) (string, bool) {
	if s == nil || root == "" || path == "" {
		return "", false
	}
	resolved, err := s.resolvePathIdentity(path)
	if err != nil || !pathWithin(root, resolved) {
		return "", false
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (a *App) syncRepositoryObservation() {
	if a == nil || a.Repository == nil || a.Sidebar == nil || a.SplitPanel == nil {
		return
	}
	visible := a.Sidebar.Visible && a.SplitPanel.ShowLeft && a.Sidebar.ActivePanel == "changes"
	if detail := a.EditorGroup.ActiveCurrentChangesWidget(); detail != nil {
		tabID := currentChangesTabID(detail.Dir)
		detail.Incarnation = a.Repository.SetCurrentChangesRoot(detail.Dir, tabID)
		a.Repository.EnsureCurrentChanges()
		visible = true
	} else {
		a.Repository.SetCurrentChangesRoot("", "")
	}
	a.Repository.SetVisible(visible)
}

func (a *App) SyncRepositoryBranch() string {
	if a == nil || a.Repository == nil || a.Status == nil || a.EditorGroup == nil {
		return ""
	}
	filePath := a.EditorGroup.ActiveFilePath()
	if a.EditorGroup.IsActiveVirtual() {
		filePath = ""
	}
	a.Repository.SetActiveFile(filePath)
	root, branch := a.Repository.ActiveRepository()
	a.Status.SetSegment(view.StatusSegment{ID: "branch", Side: "left", Priority: 100, Text: branch})
	return root
}

func (a *App) invalidateRepositoryPath(path string, resources RepositoryResource) {
	if a != nil && a.Repository != nil {
		a.Repository.InvalidatePath(path, resources)
	}
}

func (a *App) invalidateAllRepositories(resources RepositoryResource) {
	if a != nil && a.Repository != nil {
		a.Repository.InvalidateAll(resources)
	}
}

func (a *App) postRepositoryInvalidation(path string, resources RepositoryResource) {
	if a == nil || resources == 0 {
		return
	}
	if a.Screen == nil {
		if path == "" {
			a.invalidateAllRepositories(resources)
		} else {
			a.invalidateRepositoryPath(path, resources)
		}
		return
	}
	_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&RepositoryInvalidationRequest{Path: path, Resources: resources}))
}

func (a *App) handleRepositoryInvalidation(request *RepositoryInvalidationRequest) {
	if request == nil {
		return
	}
	if request.Path == "" {
		a.invalidateAllRepositories(request.Resources)
		return
	}
	a.invalidateRepositoryPath(request.Path, request.Resources)
}
