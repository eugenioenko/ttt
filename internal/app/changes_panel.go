package app

import (
	"context"
	"fmt"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"path/filepath"
	"strings"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type ChangesPanel struct {
	provider  scm.Provider
	Tree      *widgets.TreeWidget
	Input     *widgets.InputWidget
	CommitLog *widgets.TreeWidget
	Adapter   *ui.WidgetAdapter
	Split     *ui.ContentSplitWidget
	Dirs      []string
	// Screen is how a finished background read gets back onto the event loop.
	// With no screen the panel reads history inline instead — see changes_async.go.
	Screen eventPoster

	groups     []changesGroup
	multiRoot  bool
	expanded   map[string]bool
	lastLogDir string
	// commandContext remembers which tree the reader last acted in. Modal
	// widgets temporarily take focus before running a command, so live widget
	// focus cannot reliably identify the selection the command should use.
	commandContext changesCommandContext

	// logDir is the repo the commit log currently displays, as opposed to
	// lastLogDir which only guards redundant rebuilds. They differ because
	// Refresh clears the guard while the rendered log stays put.
	logDir string
	// Every appended page is tied to one immutable full HEAD snapshot.
	logAnchor      string
	logOffset      int
	logHasMore     bool
	logPagePending bool
	// commitFiles caches a commit's file list. A commit's contents never
	// change, so an entry can never go stale — only numerous, hence the bound.
	commitFiles      map[string][]scm.Change
	commitFilesOrder []string
	// commitFilesPending marks reads already in flight, so repeated expands of
	// one commit do not each start their own git process.
	commitFilesPending map[string]commitFilesRequest
	commitFilesNext    uint64
	logCancel          context.CancelFunc
	logCommits         map[string]commitFileRef
	logFiles           map[string]commitFileRef
	// logGen lets a finished read tell whether a newer one has superseded it.
	logGen int
	// commitMessages holds each repository's loaded history subjects, newest
	// first, for Up/Down recall in the commit box. See changes_commit_history.go.
	commitMessages           map[string][]string
	commitPaging             map[string]commitHistoryPageState
	commitHistoryMessages    []string
	commitHistoryDir         string
	commitHistoryDraft       string
	commitHistoryIndex       int
	commitHistoryActive      bool
	commitHistoryAnchor      string
	commitHistoryOffset      int
	commitHistoryHasMore     bool
	commitHistoryPagePending bool
	commitHistoryRequest     uint64
	commitHistoryNext        uint64
	commitHistoryCancel      context.CancelFunc
	commitHistoryRefs        map[string]struct{}
	replacingCommitHistory   bool
	// pendingLogSelection is a selection that could not be restored yet because
	// the node it names is a commit's child and those children are still being
	// read.
	pendingLogSelection string
	// logExpanded and logSelected outlive any one repo's log, so switching
	// between roots in a workspace and back returns to what was open.
	logExpanded        map[string]bool
	logSelected        map[string]string
	logFolderExpanded  map[string]bool
	workFolderExpanded map[workFolderStateKey]bool
	workNodes          map[string]workNodeRef
	workFiles          map[string]workFileRef
	fileView           string
	icons              string

	OnOpenDiff         func(dir string, change scm.Change, extended bool)
	OnOpenCommitDiff   func(dir, ref, short string, status scm.Change, extended bool)
	OnOpenCommit       func(dir, ref, short string)
	OnOpenPRDiff       func(group *ui.ChangesGroup, status git.FileStatus, extended bool)
	OnOpenPRDetail     func(group *ui.ChangesGroup)
	OnOpenFile         func(path string)
	OnRightClick       func(dir string, status scm.Change, screenX, screenY int)
	OnRightClickFolder func(dir, path string, staged bool, screenX, screenY int)
	OnPanelMenu        func(screenX, screenY int)
	OnCommit           func(dir string, message string)
	OnGroupMenu        func(dir string, screenX, screenY int)
	OnPRGroupMenu      func(group *ui.ChangesGroup, screenX, screenY int)
	OnRefreshPR        func(url string)
	OnConfirmStage     func(string, func())
	OnConfirmDiscard   func(message string, onConfirm func())
	OnError            func(message string)
	OnRefreshed        func()
	OnRefresh          func()
	OnStatusChanged    func()
	OnHistoryResult    func(error)

	PRGroups []prGroup
}

type changesCommandContext uint8

const (
	changesWorkingTree changesCommandContext = iota
	changesCommitLog
)

const (
	changesCommitRows           = 2 // input and divider above the history title
	changesHistoryMinHeight     = 4 // title plus three usable log rows
	changesWorkingTreeMinHeight = 3
)

type changesGroup struct {
	Repository scm.Repository
	Dir        string
	Name       string
	Changes    []scm.Change

	statusWarning string
}

type workFileRef struct {
	Dir    string
	Status scm.Change
	Staged bool
	Kind   workNodeKind
}

type workNodeRef struct {
	Dir    string
	Path   string
	Staged bool
	Kind   workNodeKind
	Group  int
	PR     bool
}

type workFolderStateKey struct {
	Dir  string
	Path string
	PR   bool
}

// commitFileRef ties a commit-log node back to the immutable commit it belongs
// to without parsing path content out of the node ID.
type commitFileRef struct {
	Dir string
	// Ref is opaque revision identity. Short is presentation-only.
	Ref    string
	Short  string
	Status scm.Change
}

type prGroup struct {
	Dir       string
	Name      string
	Files     []git.FileStatus
	PRURL     string
	PRBody    string
	PRDiffs   map[string]string
	PROwner   string
	PRRepo    string
	PRBaseSHA string
	PRHeadSHA string
}

func (cp *ChangesPanel) HistoryHeight() int {
	return max(cp.Split.BottomH-changesCommitRows, 0)
}

func (cp *ChangesPanel) SetHistoryHeight(height int) {
	cp.Split.BottomH = height + changesCommitRows
	cp.Split.BottomRatio = 0
}

func (a *App) persistCommitHistoryHeight() {
	height := a.Changes.HistoryHeight()
	if height == a.State.CommitHistoryHeight {
		return
	}
	a.State.CommitHistoryHeight = height
	disk := config.LoadState()
	disk.CommitHistoryHeight = a.State.CommitHistoryHeight
	if err := config.SaveState(disk); err != nil {
		a.StatusError(i18n.Format("status.failedToSaveCommitHistoryHeight", i18n.Args{"error": err.Error()}))
	}
}

func NewChangesPanel(dirs ...string) *ChangesPanel {
	return NewChangesPanelWithProvider(defaultSCMProvider(), dirs...)
}

func NewChangesPanelWithProvider(provider scm.Provider, dirs ...string) *ChangesPanel {
	cp := &ChangesPanel{
		provider:           provider,
		Dirs:               dirs,
		multiRoot:          len(dirs) > 1,
		expanded:           make(map[string]bool),
		commitFiles:        make(map[string][]scm.Change),
		logCommits:         make(map[string]commitFileRef),
		logFiles:           make(map[string]commitFileRef),
		logExpanded:        make(map[string]bool),
		logSelected:        make(map[string]string),
		logFolderExpanded:  make(map[string]bool),
		workFolderExpanded: make(map[workFolderStateKey]bool),
		workNodes:          make(map[string]workNodeRef),
		workFiles:          make(map[string]workFileRef),
		fileView:           config.GitFileViewList,

		commitFilesPending: make(map[string]commitFilesRequest),
		commitMessages:     make(map[string][]string),
	}

	cp.Input = widgets.NewInputWidget(widgets.InputConfig{
		Placeholder: i18n.Text("changes.message"),
		Bordered:    false,
		OnSubmit: func(text string) {
			cp.commitFocusedGroup()
		},
		OnChange: func(string) {
			// Editing ends recall navigation; the recall itself is exempt so
			// the next Up/Down keeps walking the history.
			if !cp.replacingCommitHistory {
				cp.resetCommitHistoryNavigation()
			}
		},
		OnKey: func(ev *tcell.EventKey) bool {
			return cp.handleCommitHistoryKey(ev)
		},
	})

	cp.Tree = widgets.NewTreeWidget(widgets.TreeConfig{
		Indent:             1,
		EmptyText:          i18n.Text("changes.noChanges"),
		TruncateLeft:       true,
		ActivateExpandable: true,
		OnCommand: func(cmd string, node *widgets.TreeNode) {
			cp.handleCommand(cmd, node)
		},
		OnMenu: func(_ []widgets.MenuEntry, node *widgets.TreeNode, sx, sy int) {
			cp.handleMenu(node, sx, sy)
		},
		OnSelect: func(node *widgets.TreeNode) {
			cp.refreshCommitLog()
		},
		OnFocus: func() {
			cp.commandContext = changesWorkingTree
		},
		OnKey: func(ev *tcell.EventKey, node *widgets.TreeNode) bool {
			return cp.handleKey(ev)
		},
	})

	cp.CommitLog = widgets.NewTreeWidget(widgets.TreeConfig{
		Indent:             1,
		EmptyText:          i18n.Text("changes.noCommits"),
		ActivateExpandable: true,
		OnSelect: func(_ *widgets.TreeNode) {
			// A deferred restore belongs to the selection that existed before the
			// rebuild. Once the reader moves, their newer choice owns the cursor.
			cp.pendingLogSelection = ""
		},
		OnFocus: func() {
			cp.commandContext = changesCommitLog
		},
		OnExpand: func(node *widgets.TreeNode) {
			cp.loadCommitFiles(node)
		},
		OnCommand: func(cmd string, node *widgets.TreeNode) {
			if cmd == "activate" {
				if isCommitFolderNode(node) {
					node.Expanded = !node.Expanded
					cp.CommitLog.SetItems(cp.CommitLog.Config.Items)
					return
				}
				cp.openCommitLogNode(node)
			}
		},
		OnMenu: func(_ []widgets.MenuEntry, _ *widgets.TreeNode, sx, sy int) {
			cp.showPanelMenu(sx, sy)
		},
		OnKey: func(ev *tcell.EventKey, node *widgets.TreeNode) bool {
			return cp.handleCommitLogKey(ev, node)
		},
	})

	logTitle := widgets.NewTitleWidget(widgets.TitleConfig{Title: i18n.Text("changes.commitHistory")})

	logBox := &widgets.BoxWidget{}
	logBox.Child = cp.CommitLog

	divHistory := widgets.NewDividerWidget(widgets.DividerConfig{})

	bottom := widgets.NewVStackWidget(cp.Input, divHistory, logTitle, logBox)

	cp.Split = ui.NewContentSplitWidget()
	cp.Split.Top = cp.Tree
	cp.Split.Bottom = bottom
	cp.Split.ShowBottom = true
	cp.Split.BottomH = 0
	cp.Split.BottomRatio = 0.5
	cp.Split.MinBottomH = changesCommitRows + changesHistoryMinHeight
	cp.Split.MinTopH = changesWorkingTreeMinHeight
	cp.Split.OnResize = func(height int) {
		cp.Split.BottomH = height
	}

	cp.Adapter = ui.NewWidgetAdapter(cp.Split)

	// App.Init installs the event poster before the first refresh so history can
	// load asynchronously. Tests without an event loop can call Refresh inline.
	return cp
}

func (cp *ChangesPanel) SetDirs(dirs []string) {
	cp.Dirs = dirs
	cp.multiRoot = len(dirs) > 1
	cp.Refresh()
}

// applied reports a git failure and refreshes either way, so the panel never
// silently redraws unchanged after an operation that did not happen.
func (cp *ChangesPanel) applied(err error) {
	if err != nil && cp.OnError != nil {
		cp.OnError(err.Error())
	}
	if cp.OnStatusChanged != nil {
		cp.OnStatusChanged()
	} else {
		cp.Refresh()
	}
}

// paths splits a file list into the untracked ones, which are deleted outright,
// and the rest, which are checked out from HEAD.
func discardPaths(files []scm.Change) (untracked, tracked []string) {
	for _, f := range files {
		if f.Kind == scm.Untracked {
			untracked = append(untracked, f.Path)
		} else {
			tracked = append(tracked, f.Path)
		}
	}
	return untracked, tracked
}

func filePaths(files []scm.Change) []string {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	return paths
}

// unstagePaths includes a rename's old path: resetting only the new path
// leaves the old path's deletion staged.
func unstagePaths(files ...scm.Change) []string {
	var paths []string
	for _, f := range files {
		if f.Kind == scm.Renamed && f.OldPath != "" {
			paths = append(paths, f.OldPath)
		}
		paths = append(paths, f.Path)
	}
	return paths
}

func (cp *ChangesPanel) Refresh() {
	cp.cancelHistoryReads()
	dirs := append([]string(nil), cp.Dirs...)
	cp.applyWorkingTree(readChangesGroups(cp.provider, dirs))
	cp.lastLogDir = ""
	cp.refreshCommitLog()
}

func (cp *ChangesPanel) applyWorkingTree(groups []changesGroup) {
	cp.saveExpanded()
	cp.groups = groups
	cp.multiRoot = len(cp.groups)+len(cp.PRGroups) > 1
	cp.buildTree()
	if cp.OnRefreshed != nil {
		cp.OnRefreshed()
	}
}

func (cp *ChangesPanel) refreshCommitLog() {
	dir := cp.selectedGroupDir()
	if dir == "" && len(cp.groups) > 0 {
		dir = cp.groups[0].Dir
	}
	if dir == "" {
		// Emptying the log is a desired state too, so it has to invalidate a
		// read still running — otherwise that read arrives and resurrects the
		// repository that was just cleared.
		cp.cancelHistoryReads()
		cp.logGen++
		cp.saveCommitLogState()
		cp.lastLogDir = ""
		cp.logDir = ""
		cp.resetHistoryPaging()
		cp.CommitLog.SetItems(nil)
		return
	}
	if dir == cp.lastLogDir {
		return
	}
	if dir != cp.logDir {
		cp.cancelCommitFileReads()
		cp.saveCommitLogState()
		cp.logDir = ""
		cp.resetHistoryPaging()
		cp.logCommits = make(map[string]commitFileRef)
		cp.logFiles = make(map[string]commitFileRef)
		cp.CommitLog.SetItems([]*widgets.TreeNode{{ID: "history:loading", Label: i18n.Text("general.loading"), Muted: true}})
	}
	cp.lastLogDir = dir
	cp.logGen++
	gen := cp.logGen
	cp.cancelLogRead()
	source := repositorySource{root: dir, repository: cp.repository(dir), provider: cp.provider}
	ctx, cancel := context.WithTimeout(context.Background(), commitHistoryTimeout)
	cp.logCancel = cancel
	if cp.Screen == nil {
		result := readCommitLog(ctx, source, gen)
		cancel()
		cp.ApplyCommitLog(result)
		return
	}
	screen := cp.Screen
	go func() {
		result := readCommitLog(ctx, source, gen)
		cancel()
		_ = screen.PostEvent(tcell.NewEventInterrupt(result))
	}()
}

func (cp *ChangesPanel) cancelLogRead() {
	if cp.logCancel != nil {
		cp.logCancel()
		cp.logCancel = nil
	}
}

func (cp *ChangesPanel) cancelCommitFileReads() {
	for _, request := range cp.commitFilesPending {
		request.Cancel()
	}
	cp.commitFilesPending = make(map[string]commitFilesRequest)
}

func (cp *ChangesPanel) cancelHistoryReads() {
	cp.cancelLogRead()
	cp.cancelCommitFileReads()
}

func (cp *ChangesPanel) resetHistoryPaging() {
	cp.logAnchor = ""
	cp.logOffset = 0
	cp.logHasMore = false
	cp.logPagePending = false
}

func (cp *ChangesPanel) RefreshHistory() {
	cp.lastLogDir = ""
	cp.refreshCommitLog()
}

func (cp *ChangesPanel) CancelHistoryRead() {
	cp.cancelHistoryReads()
	cp.cancelRecallHistoryRead()
	cp.logGen++
	cp.logPagePending = false
}

func (cp *ChangesPanel) cancelRecallHistoryRead() {
	if cp.commitHistoryCancel != nil {
		cp.commitHistoryCancel()
		cp.commitHistoryCancel = nil
	}
	cp.commitHistoryRequest = 0
	cp.commitHistoryPagePending = false
}

func (cp *ChangesPanel) Shutdown() {
	cp.CancelHistoryRead()
}

func (cp *ChangesPanel) loadOlderHistory() {
	if cp.logPagePending || cp.logCancel != nil || !cp.logHasMore || cp.logDir == "" || cp.logAnchor == "" {
		return
	}
	cp.logPagePending = true
	cp.replaceHistoryLoadNode(true, false)
	cp.startCommitLogPageRead(cp.logDir, cp.logAnchor, cp.logOffset, false)
}

func (cp *ChangesPanel) loadOlderRecallHistory() {
	if cp.commitHistoryPagePending || cp.commitHistoryCancel != nil || cp.commitHistoryRequest != 0 || !cp.commitHistoryActive || !cp.commitHistoryHasMore || cp.commitHistoryDir == "" || cp.commitHistoryAnchor == "" {
		return
	}
	cp.commitHistoryPagePending = true
	cp.startCommitLogPageRead(cp.commitHistoryDir, cp.commitHistoryAnchor, cp.commitHistoryOffset, true)
}

func (cp *ChangesPanel) startCommitLogPageRead(dir, anchor string, offset int, recall bool) {
	gen := cp.logGen
	var recallRequest uint64
	if recall {
		gen = 0
		cp.commitHistoryNext++
		recallRequest = cp.commitHistoryNext
		cp.commitHistoryRequest = recallRequest
	}
	source := repositorySource{root: dir, repository: cp.repository(dir), provider: cp.provider}
	ctx, cancel := context.WithTimeout(context.Background(), commitHistoryTimeout)
	if recall {
		cp.commitHistoryCancel = cancel
	} else {
		cp.logCancel = cancel
	}
	run := func() *CommitLogResult {
		result := readCommitLogPage(ctx, source, anchor, offset, gen)
		result.Recall = recall
		result.RecallRequest = recallRequest
		cancel()
		return result
	}
	if cp.Screen == nil {
		cp.ApplyCommitLog(run())
		return
	}
	screen := cp.Screen
	go func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(run()))
	}()
}

// saveCommitLogState records the currently rendered log's expansion and
// selection before it is thrown away. Collapsed entries are dropped rather than
// stored as false: absent already means collapsed, and that keeps the map the
// size of what is open rather than of everything ever opened.
func (cp *ChangesPanel) saveCommitLogState() {
	if cp.logDir == "" {
		return
	}
	for _, node := range cp.CommitLog.Config.Items {
		if _, ok := cp.logCommits[node.ID]; !ok {
			continue
		}
		key := commitLogStateKey(cp.logDir, node.ID)
		if node.Expanded {
			cp.logExpanded[key] = true
		} else {
			delete(cp.logExpanded, key)
		}
		cp.saveCommitFolderState(node.Children)
	}
	if cp.pendingLogSelection != "" {
		// A second rebuild can land while the selected child's read is still in
		// flight. Preserve the identity that can still arrive, not the parent row
		// where the cursor is resting temporarily.
		cp.logSelected[cp.logDir] = cp.pendingLogSelection
	} else if node := cp.CommitLog.Selected(); node != nil {
		cp.logSelected[cp.logDir] = node.ID
	}
}

func (cp *ChangesPanel) saveCommitFolderState(nodes []*widgets.TreeNode) {
	for _, node := range nodes {
		if isCommitFolderNode(node) {
			cp.logFolderExpanded[node.ID] = node.Expanded
		}
		cp.saveCommitFolderState(node.Children)
	}
}

func commitLogStateKey(dir, nodeID string) string {
	return dir + "\x00" + nodeID
}

// commitFilesCacheMax bounds the file-list cache. Entries are small and never
// go stale, so the only reason to evict is that a long session browsing history
// would otherwise grow one entry per commit ever opened, without limit.
const commitFilesCacheMax = 256

func (cp *ChangesPanel) cacheCommitFiles(key string, files []scm.Change) {
	if _, exists := cp.commitFiles[key]; !exists {
		cp.commitFilesOrder = append(cp.commitFilesOrder, key)
	}
	cp.commitFiles[key] = files
	for len(cp.commitFilesOrder) > commitFilesCacheMax {
		oldest := cp.commitFilesOrder[0]
		cp.commitFilesOrder = cp.commitFilesOrder[1:]
		delete(cp.commitFiles, oldest)
	}
}

// loadCommitFiles fills in a commit's children when it is expanded. TreeWidget
// calls this before it re-flattens, so mutating Children here is enough — no
// second SetItems.
func (cp *ChangesPanel) loadCommitFiles(node *widgets.TreeNode) {
	commit, ok := cp.logCommits[node.ID]
	if !ok {
		return
	}
	// A read still running keeps its placeholder; one that failed is retried,
	// since the failure was never cached.
	if len(node.Children) > 0 {
		first := node.Children[0].ID
		if first != node.ID+errorSuffix {
			return
		}
	}
	node.Children = cp.commitChildren(commit.Dir, commit.Ref, commit.Short, node.ID)
}

// commitChildren returns what to render under a commit. A cached list renders
// straight away; anything else has to be read, and git must not run on the
// event path — so the read is started and a placeholder stands in until it
// lands. A panel with no screen has no event loop to come back through and
// reads inline instead.
func (cp *ChangesPanel) commitChildren(dir, ref, short, parentID string) []*widgets.TreeNode {
	if files, cached := cp.commitFiles[dir+"\x00"+ref]; cached {
		return cp.commitFileNodes(dir, ref, short, parentID, files)
	}
	if cp.Screen == nil {
		ctx, cancel := context.WithTimeout(context.Background(), commitFilesTimeout)
		defer cancel()
		source := repositorySource{root: dir, repository: cp.repository(dir), provider: cp.provider}
		r := readCommitFiles(ctx, 0, source, ref, short, parentID)
		cp.recordCommitFiles(r)
		return cp.childrenFor(r)
	}
	cp.fetchCommitFiles(dir, ref, short, parentID)
	return []*widgets.TreeNode{{
		ID:    parentID + loadingSuffix,
		Label: i18n.Text("general.loading"),
		Muted: true,
	}}
}

const (
	loadingSuffix = ":loading"
	errorSuffix   = ":error"
	emptySuffix   = ":empty"
)

func errorNode(parentID string) *widgets.TreeNode {
	return &widgets.TreeNode{ID: parentID + errorSuffix, Label: i18n.Text("changes.readCommitFailedLabel"), Muted: true}
}

func (cp *ChangesPanel) commitFileNodes(dir, ref, short, parentID string, files []scm.Change) []*widgets.TreeNode {
	if len(files) == 0 {
		// An expandable node that opens onto nothing reads as broken. A merge
		// that changed nothing against its first parent is the usual cause.
		return []*widgets.TreeNode{{ID: parentID + emptySuffix, Label: i18n.Text("general.noFiles"), Muted: true}}
	}
	makeLeaf := func(change scm.Change) *widgets.TreeNode {
		f := change
		id := fmt.Sprintf("cfile:%s:%s", parentID, f.Path)
		cp.logFiles[id] = commitFileRef{Dir: dir, Ref: ref, Short: short, Status: f}
		node := &widgets.TreeNode{
			ID:           id,
			Label:        f.Path,
			Icon:         ui.ChangeBadge(f),
			IconStyle:    ui.ChangeStyle(f.Kind, false),
			TruncateLeft: true,
		}
		cp.decorateFileNode(node, f.Path)
		return node
	}
	if cp.fileView == config.GitFileViewList {
		nodes := make([]*widgets.TreeNode, 0, len(files))
		for _, f := range files {
			nodes = append(nodes, makeLeaf(f))
		}
		return nodes
	}
	return compactFileTree("history:"+parentID, files, makeLeaf, cp.logFolderExpanded)
}

func (cp *ChangesPanel) openCommitFile(node *widgets.TreeNode, extended bool) {
	if node == nil || cp.OnOpenCommitDiff == nil {
		return
	}
	ref, ok := cp.logFiles[node.ID]
	if !ok {
		return
	}
	cp.OnOpenCommitDiff(ref.Dir, ref.Ref, ref.Short, ref.Status, extended)
}

func (cp *ChangesPanel) openCommitLogNode(node *widgets.TreeNode) {
	if node == nil {
		return
	}
	if node.ID == historyLoadOlderID {
		cp.loadOlderHistory()
		return
	}
	if commit, ok := cp.logCommits[node.ID]; ok {
		if cp.OnOpenCommit != nil {
			cp.OnOpenCommit(commit.Dir, commit.Ref, commit.Short)
		}
		return
	}
	cp.openCommitFile(node, false)
}

func (cp *ChangesPanel) handleCommitLogKey(ev *tcell.EventKey, node *widgets.TreeNode) bool {
	if ev.Key() != tcell.KeyRune {
		return false
	}
	switch term.KeyRune(ev) {
	case 'r', 'R':
		if cp.OnRefresh != nil {
			cp.OnRefresh()
		} else {
			cp.Refresh()
		}
		return true
	case 'c', 'o', 'v':
		cp.openCommitLogNode(node)
		return true
	case 'e':
		if node == nil {
			return false
		}
		if _, isCommit := cp.logCommits[node.ID]; isCommit {
			cp.openCommitLogNode(node)
		} else {
			cp.openCommitFile(node, true)
		}
		return true
	}
	return false
}

func (cp *ChangesPanel) saveExpanded() {
	var visit func([]*widgets.TreeNode)
	visit = func(nodes []*widgets.TreeNode) {
		for _, node := range nodes {
			if node.Expandable || len(node.Children) > 0 {
				cp.expanded[node.ID] = node.Expanded
			}
			if ref, ok := cp.workNodes[node.ID]; ok && (ref.Kind == workNodeFolder || ref.Kind == workNodePRFolder) {
				cp.workFolderExpanded[workFolderStateKey{Dir: ref.Dir, Path: ref.Path, PR: ref.PR}] = node.Expanded
			}
			visit(node.Children)
		}
	}
	visit(cp.Tree.Config.Items)
}

// ExpandAll opens the working-tree hierarchy and every already-loaded folder
// in commit file trees. Commit rows remain untouched so this never starts a
// history-wide burst of Git reads.
func (cp *ChangesPanel) ExpandAll() {
	cp.Tree.ExpandAll()
	cp.setCommitFoldersExpanded(true)
	cp.saveExpanded()
}

func (cp *ChangesPanel) CollapseAll() {
	cp.Tree.CollapseAll()
	cp.setCommitFoldersExpanded(false)
	cp.saveExpanded()
}

func (cp *ChangesPanel) setCommitFoldersExpanded(expanded bool) {
	var visit func([]*widgets.TreeNode)
	visit = func(nodes []*widgets.TreeNode) {
		for _, node := range nodes {
			if isCommitFolderNode(node) {
				node.Expanded = expanded
				cp.logFolderExpanded[node.ID] = expanded
			}
			visit(node.Children)
		}
	}
	visit(cp.CommitLog.Config.Items)
	cp.CommitLog.SetItems(cp.CommitLog.Config.Items)
}

func (cp *ChangesPanel) restoreExpanded(node *widgets.TreeNode) {
	if ref, ok := cp.workNodes[node.ID]; ok && (ref.Kind == workNodeFolder || ref.Kind == workNodePRFolder) {
		if exp, ok := cp.workFolderExpanded[workFolderStateKey{Dir: ref.Dir, Path: ref.Path, PR: ref.PR}]; ok {
			node.Expanded = exp
		}
	} else if exp, ok := cp.expanded[node.ID]; ok {
		node.Expanded = exp
	}
	for _, child := range node.Children {
		cp.restoreExpanded(child)
	}
}

func (cp *ChangesPanel) buildTree() {
	selected := ""
	var selectedFile workFileRef
	selectedWasFile := false
	if node := cp.Tree.Selected(); node != nil {
		selected = node.ID
		selectedFile, selectedWasFile = cp.workFiles[node.ID]
	}
	cp.workNodes = make(map[string]workNodeRef)
	cp.workFiles = make(map[string]workFileRef)
	var roots []*widgets.TreeNode

	for gi, g := range cp.groups {
		var sectionNodes []*widgets.TreeNode
		stagedFiles, workingFiles := g.filesIn(scm.Staged), g.filesIn(scm.WorkingTree)

		if len(stagedFiles) > 0 {
			id := workingNodeID(workNodeSection, g.Dir, "", true)
			cp.workNodes[id] = workNodeRef{Dir: g.Dir, Staged: true, Kind: workNodeSection, Group: gi}
			stagedNode := &widgets.TreeNode{
				ID:         id,
				Label:      i18n.Format("changes.stagedHeading", i18n.Args{"stagedCount": len(stagedFiles)}),
				Expandable: true,
				Expanded:   true,
				Muted:      true,
				Actions: []widgets.Action{
					{Icon: string(icons.Rune(icons.Remove)), Command: "unstageAll"},
				},
			}
			if !cp.supportsStaging(g.Dir) {
				stagedNode.Actions = nil
			}
			stagedNode.Children = cp.fileNodes(g.Dir, stagedFiles, true, gi, false)
			sectionNodes = append(sectionNodes, stagedNode)
		}

		if len(workingFiles) > 0 {
			id := workingNodeID(workNodeSection, g.Dir, "", false)
			cp.workNodes[id] = workNodeRef{Dir: g.Dir, Kind: workNodeSection, Group: gi}
			changesNode := &widgets.TreeNode{
				ID:         id,
				Label:      i18n.Format("changes.changes", i18n.Args{"unstagedCount": len(workingFiles)}),
				Expandable: true,
				Expanded:   true,
				Muted:      true,
				Actions: []widgets.Action{
					{Icon: string(icons.Rune(icons.Discard)), Command: "discardAll"},
					{Icon: string(icons.Rune(icons.Add)), Command: "stageAll"},
				},
			}
			if !cp.supportsStaging(g.Dir) {
				changesNode.Actions = changesNode.Actions[:1]
			}
			if cp.supportsStaging(g.Dir) && len(cp.discardable(g.Dir, workingFiles)) == 0 {
				changesNode.Actions = changesNode.Actions[1:]
			}
			changesNode.Children = cp.fileNodes(g.Dir, workingFiles, false, gi, false)
			sectionNodes = append(sectionNodes, changesNode)
		}

		if cp.multiRoot {
			id := workingNodeID(workNodeRoot, g.Dir, "", false)
			cp.workNodes[id] = workNodeRef{Dir: g.Dir, Kind: workNodeRoot, Group: gi}
			root := &widgets.TreeNode{
				ID:         id,
				Label:      g.Name,
				Expandable: true,
				Expanded:   true,
				Children:   sectionNodes,
				Actions: []widgets.Action{
					{Icon: string(icons.Rune(icons.More)), Command: "groupMenu"},
				},
			}
			roots = append(roots, root)
		} else {
			roots = append(roots, sectionNodes...)
		}
	}

	for pi, pg := range cp.PRGroups {
		id := workingNodeID(workNodePRRoot, pg.Dir, pg.Name, false)
		cp.workNodes[id] = workNodeRef{Dir: pg.Dir, Path: pg.Name, Kind: workNodePRRoot, Group: pi, PR: true}
		prRoot := &widgets.TreeNode{
			ID:         id,
			Label:      pg.Name,
			Expandable: true,
			Expanded:   true,
			Actions: []widgets.Action{
				{Icon: string(icons.Rune(icons.More)), Command: "prGroupMenu"},
			},
		}
		prRoot.Children = cp.fileNodes(pg.Dir, git.ToChanges(pg.Files), false, pi, true)
		clearTreeActions(prRoot.Children)
		roots = append(roots, prRoot)
	}

	for _, root := range roots {
		cp.restoreExpanded(root)
	}

	cp.Tree.SetItems(roots)
	if revealTreeSelection(cp.Tree, selected) || !selectedWasFile {
		return
	}
	if group := selectedFile.Status.Group; group != "" && group != scm.WorkingTree && group != scm.Staged {
		return
	}
	fallbackID := workingNodeID(selectedFile.Kind, selectedFile.Dir, selectedFile.Status.Path, !selectedFile.Staged)
	revealTreeSelection(cp.Tree, fallbackID)
}

func clearTreeActions(nodes []*widgets.TreeNode) {
	for _, node := range nodes {
		node.Actions = nil
		clearTreeActions(node.Children)
	}
}

func (cp *ChangesPanel) fileNode(dir string, f scm.Change, staged bool, kind workNodeKind, group int, pr bool) *widgets.TreeNode {
	icon := ui.ChangeBadge(f)
	iconStyle := ui.ChangeStyle(f.Kind, false)
	actionIcon := string(icons.Rune(icons.Add))
	actionCmd := "stage"
	if staged {
		actionIcon = string(icons.Rune(icons.Remove))
		actionCmd = "unstage"
	}
	id := workingNodeID(kind, dir, f.Path, staged)
	if !pr {
		id = workingChangeNodeID(kind, dir, f.Path, f.Group)
	}
	cp.workFiles[id] = workFileRef{Dir: dir, Status: f, Staged: staged, Kind: kind}
	cp.workNodes[id] = workNodeRef{Dir: dir, Path: f.Path, Staged: staged, Kind: kind, Group: group, PR: pr}
	node := &widgets.TreeNode{
		ID:        id,
		Label:     f.Path,
		Icon:      icon,
		IconStyle: iconStyle,
		Actions: []widgets.Action{
			{Icon: actionIcon, Command: actionCmd},
		},
	}
	if !pr && !cp.supportsStaging(dir) {
		node.Actions = nil
	}
	cp.decorateFileNode(node, f.Path)
	return node
}

func (cp *ChangesPanel) TotalChanges() int {
	n := 0
	for _, g := range cp.groups {
		n += len(g.Changes)
	}
	return n
}

func (cp *ChangesPanel) commitFocusedGroup() {
	msg := cp.Input.Text()
	if msg == "" {
		return
	}
	dir := cp.commitHistoryTargetDir()
	if dir != "" && cp.OnCommit != nil {
		cp.OnCommit(dir, msg)
		cp.Input.Clear()
	}
}

func (cp *ChangesPanel) selectedGroupDir() string {
	node := cp.Tree.Selected()
	if node == nil {
		return ""
	}
	dir, _, _, ok := cp.parseFileNode(node)
	if ok {
		return dir
	}
	if ref, found := cp.workNodes[node.ID]; found && !ref.PR {
		return ref.Dir
	}
	return ""
}

func (cp *ChangesPanel) selectedInPR() bool {
	node := cp.Tree.Selected()
	if node == nil {
		return false
	}
	ref, found := cp.workNodes[node.ID]
	return found && ref.PR
}

func (cp *ChangesPanel) handleCommand(cmd string, node *widgets.TreeNode) {
	dir, status, staged, ok := cp.parseFileNode(node)
	switch cmd {
	case "activate":
		if ok {
			cp.openDiff(dir, status, false)
			return
		}
		ref, found := cp.workNodes[node.ID]
		if found && ref.Kind == workNodePRRoot && ref.Group >= 0 && ref.Group < len(cp.PRGroups) && cp.OnOpenPRDetail != nil {
			cp.OnOpenPRDetail(cp.toUIChangesGroup(&cp.PRGroups[ref.Group]))
			return
		}
		node.Expanded = !node.Expanded
		cp.Tree.SetItems(cp.Tree.Config.Items)
	case "stage":
		if ok && !staged {
			cp.stageChanges(dir, []scm.Change{status})
		}
	case "unstage":
		if ok && staged {
			cp.applied(cp.stagePaths(dir, true, unstagePaths(status)...))
		}
	case "stageFolder":
		cp.stageFolder(node)
	case "unstageFolder":
		cp.unstageFolder(node)
	case "discardFolder":
		cp.confirmDiscardFolder(node)
	case "stageAll":
		gi := cp.groupIndexFromNode(node)
		if gi >= 0 {
			cp.stageAllInGroup(gi)
		}
	case "unstageAll":
		gi := cp.groupIndexFromNode(node)
		if gi >= 0 {
			cp.unstageAllInGroup(gi)
		}
	case "discardAll":
		gi := cp.groupIndexFromNode(node)
		if gi >= 0 {
			cp.confirmDiscardAll(gi)
		}
	case "groupMenu":
		r := cp.Tree.GetRect()
		cp.handleMenu(node, r.X+r.W-2, r.Y+cp.Tree.SelectedIndex()-cp.Tree.ScrollTop())
	case "prGroupMenu":
		r := cp.Tree.GetRect()
		cp.handleMenu(node, r.X+r.W-2, r.Y+cp.Tree.SelectedIndex()-cp.Tree.ScrollTop())
	}
}

func (cp *ChangesPanel) handleKey(ev *tcell.EventKey) bool {
	if ev.Key() != tcell.KeyRune {
		return false
	}
	inPR := cp.selectedInPR()
	switch term.KeyRune(ev) {
	case 'r', 'R':
		if inPR {
			cp.refreshSelectedPR()
		} else if cp.OnRefresh != nil {
			cp.OnRefresh()
		} else {
			cp.Refresh()
		}
		return true
	case ' ', 's':
		if !inPR {
			cp.ToggleStageSelected()
		}
		return true
	case 'a', 'A':
		if !inPR {
			cp.stageAll()
		}
		return true
	case 'u', 'U':
		if !inPR {
			cp.unstageAll()
		}
		return true
	case 'd':
		if !inPR {
			cp.DiscardSelected()
		}
		return true
	case 'D':
		if !inPR {
			node := cp.Tree.Selected()
			if node != nil {
				gi := cp.groupIndexFromNode(node)
				if gi >= 0 {
					cp.confirmDiscardAll(gi)
				}
			}
		}
		return true
	case 'o', 'v':
		cp.ActivateSelected()
		return true
	case 'c':
		cp.OpenSelectedDiff(false)
		return true
	case 'e':
		cp.OpenSelectedDiff(true)
		return true
	}
	return false
}

func (cp *ChangesPanel) refreshSelectedPR() {
	node := cp.Tree.Selected()
	if node == nil {
		return
	}
	for _, pg := range cp.PRGroups {
		if strings.HasPrefix(node.ID, "pr:") && node.Label == pg.Name {
			if cp.OnRefreshPR != nil && pg.PRURL != "" {
				cp.RemovePRGroup(pg.Name)
				cp.OnRefreshPR(pg.PRURL)
			}
			return
		}
	}
	dir, _, _, ok := cp.parseFileNode(node)
	if ok {
		for _, pg := range cp.PRGroups {
			if pg.Dir == dir {
				if cp.OnRefreshPR != nil && pg.PRURL != "" {
					cp.RemovePRGroup(pg.Name)
					cp.OnRefreshPR(pg.PRURL)
				}
				return
			}
		}
	}
}

func (cp *ChangesPanel) handleMenu(node *widgets.TreeNode, sx, sy int) {
	dir, status, _, ok := cp.parseFileNode(node)
	if ok && cp.OnRightClick != nil {
		cp.OnRightClick(dir, status, sx, sy)
		return
	}
	if ref, isFolder := cp.folderRef(node); isFolder {
		if cp.OnRightClickFolder != nil {
			cp.OnRightClickFolder(ref.Dir, ref.Path, ref.Staged, sx, sy)
		}
		return
	}
	if ref, found := cp.workNodes[node.ID]; found && ref.Kind == workNodePRRoot && ref.Group >= 0 && ref.Group < len(cp.PRGroups) {
		if cp.OnPRGroupMenu != nil {
			uiGroup := cp.toUIChangesGroup(&cp.PRGroups[ref.Group])
			cp.OnPRGroupMenu(uiGroup, sx, sy)
		}
		return
	}
	if ref, found := cp.workNodes[node.ID]; found && ref.Kind == workNodeRoot {
		if cp.OnGroupMenu != nil {
			cp.OnGroupMenu(ref.Dir, sx, sy)
		}
		return
	}
	cp.showPanelMenu(sx, sy)
}

func (cp *ChangesPanel) showPanelMenu(sx, sy int) {
	if cp.OnPanelMenu != nil {
		cp.OnPanelMenu(sx, sy)
	}
}

func (cp *ChangesPanel) openDiff(dir string, status scm.Change, extended bool) {
	for _, pg := range cp.PRGroups {
		if pg.Dir == dir {
			if cp.OnOpenPRDiff != nil {
				uiGroup := cp.toUIChangesGroup(&pg)
				cp.OnOpenPRDiff(uiGroup, git.FromChange(status), extended)
			}
			return
		}
	}
	if cp.OnOpenDiff != nil {
		cp.OnOpenDiff(dir, status, extended)
	}
}

func (cp *ChangesPanel) parseFileNode(node *widgets.TreeNode) (dir string, status scm.Change, staged bool, ok bool) {
	if node == nil {
		return
	}
	ref, found := cp.workFiles[node.ID]
	if !found {
		return "", scm.Change{}, false, false
	}
	return ref.Dir, ref.Status, ref.Staged, true
}

func (cp *ChangesPanel) groupIndexFromNode(node *widgets.TreeNode) int {
	if node != nil {
		if ref, ok := cp.workNodes[node.ID]; ok && !ref.PR {
			return ref.Group
		}
	}
	return -1
}

// folderRef reports the working-tree folder row a node names, so folder actions
// can never run against a file row or a pull-request row.
func (cp *ChangesPanel) folderRef(node *widgets.TreeNode) (workNodeRef, bool) {
	if node == nil {
		return workNodeRef{}, false
	}
	ref, ok := cp.workNodes[node.ID]
	return ref, ok && !ref.PR && ref.Kind == workNodeFolder
}

// folderFiles collects every file below a folder row. The tree builds all
// children eagerly, so a collapsed folder stages and discards the same set as
// an expanded one.
func (cp *ChangesPanel) folderFiles(node *widgets.TreeNode) []scm.Change {
	var files []scm.Change
	var visit func(nodes []*widgets.TreeNode)
	visit = func(nodes []*widgets.TreeNode) {
		for _, n := range nodes {
			if file, ok := cp.workFiles[n.ID]; ok {
				files = append(files, file.Status)
				continue
			}
			visit(n.Children)
		}
	}
	visit(node.Children)
	return files
}

func (cp *ChangesPanel) stageFolder(node *widgets.TreeNode) {
	ref, ok := cp.folderRef(node)
	if !ok || ref.Staged {
		return
	}
	if files := cp.folderFiles(node); len(files) > 0 {
		cp.stageChanges(ref.Dir, files)
	}
}

func (cp *ChangesPanel) unstageFolder(node *widgets.TreeNode) {
	ref, ok := cp.folderRef(node)
	if !ok || !ref.Staged {
		return
	}
	if files := cp.folderFiles(node); len(files) > 0 {
		cp.applied(cp.stagePaths(ref.Dir, true, unstagePaths(files...)...))
	}
}

func (cp *ChangesPanel) confirmDiscardFolder(node *widgets.TreeNode) {
	ref, ok := cp.folderRef(node)
	if !ok || ref.Staged || cp.OnConfirmDiscard == nil {
		return
	}
	files := cp.discardable(ref.Dir, cp.folderFiles(node))
	if len(files) == 0 {
		return
	}
	var msg string
	if cp.isJujutsu(ref.Dir) {
		msg = i18n.Format("changes.jjDiscardFolder", i18n.Args{"changeCount": len(files), "folder": ref.Path})
	} else {
		msg = i18n.Format("changes.discardFolderChangesThisIsIrreversible", i18n.Args{"changeCount": len(files), "folder": ref.Path})
	}
	cp.OnConfirmDiscard(msg, func() {
		cp.applied(cp.discardChanges(ref.Dir, files))
	})
}

// SelectedFolder reports the working-tree folder row that is selected, if any.
func (cp *ChangesPanel) SelectedFolder() (dir, path string, staged, ok bool) {
	if cp.commandContext != changesWorkingTree {
		return
	}
	ref, ok := cp.folderRef(cp.Tree.Selected())
	if !ok {
		return
	}
	return ref.Dir, ref.Path, ref.Staged, true
}

func (cp *ChangesPanel) stageAll() {
	var batches []changesGroup
	for _, g := range cp.groups {
		if cp.supportsStaging(g.Dir) {
			batches = append(batches, changesGroup{Dir: g.Dir, Changes: g.filesIn(scm.WorkingTree)})
		}
	}
	cp.stageBatches(batches)

}

func (cp *ChangesPanel) unstageAll() {
	var err error
	for _, g := range cp.groups {
		if !cp.supportsStaging(g.Dir) {
			continue
		}
		if e := cp.stagePaths(g.Dir, true, unstagePaths(g.filesIn(scm.Staged)...)...); e != nil && err == nil {
			err = e
		}
	}
	cp.applied(err)
}

func (cp *ChangesPanel) stageAllInGroup(gi int) {
	if gi < 0 || gi >= len(cp.groups) {
		return
	}
	g := cp.groups[gi]
	cp.stageChanges(g.Dir, g.filesIn(scm.WorkingTree))
}

func (cp *ChangesPanel) unstageAllInGroup(gi int) {
	if gi < 0 || gi >= len(cp.groups) {
		return
	}
	g := cp.groups[gi]
	cp.applied(cp.stagePaths(g.Dir, true, unstagePaths(g.filesIn(scm.Staged)...)...))
}

func (cp *ChangesPanel) discardable(dir string, files []scm.Change) []scm.Change {
	if cp.isJujutsu(dir) {
		return files
	}
	var result []scm.Change
	for _, f := range files {
		if f.Kind != scm.Conflicted {
			result = append(result, f)
		}
	}
	return result
}

func (cp *ChangesPanel) confirmDiscard(dir string, f scm.Change) {
	if cp.OnConfirmDiscard == nil || (f.Kind == scm.Conflicted && !cp.isJujutsu(dir)) {
		return
	}
	var msg string
	switch {
	case cp.isJujutsu(dir):
		msg = i18n.Format("changes.jjDiscardFile", i18n.Args{"path": f.Path})
	case f.Kind == scm.Untracked:
		msg = i18n.Format("changes.deleteUntrackedFileThisIsIrreversible", i18n.Args{"path": f.Path})
	default:
		msg = i18n.Format("changes.discardChangesToThisIsIrreversible", i18n.Args{"path": f.Path})
	}
	cp.OnConfirmDiscard(msg, func() {
		cp.applied(cp.discardChanges(dir, []scm.Change{f}))
	})
}

func (cp *ChangesPanel) confirmDiscardAll(gi int) {
	if cp.OnConfirmDiscard == nil || gi < 0 || gi >= len(cp.groups) {
		return
	}
	g := cp.groups[gi]
	files := cp.discardable(g.Dir, g.filesIn(scm.WorkingTree))
	if len(files) == 0 {
		return
	}
	var msg string
	if cp.isJujutsu(g.Dir) {
		msg = i18n.Format("changes.jjDiscardAll", i18n.Args{"unstagedCount": len(files)})
	} else {
		msg = i18n.Format("changes.discardAllChangesThisIsIrreversible", i18n.Args{"unstagedCount": len(files)})
	}
	cp.OnConfirmDiscard(msg, func() {
		cp.applied(cp.discardChanges(g.Dir, files))
	})
}

func (cp *ChangesPanel) SelectedFile() (dir string, status scm.Change, ok bool) {
	if cp.commandContext != changesWorkingTree {
		return
	}
	node := cp.Tree.Selected()
	if node == nil {
		return
	}
	dir, status, _, ok = cp.parseFileNode(node)
	return
}

func (cp *ChangesPanel) SelectedFullPath() string {
	dir, status, ok := cp.SelectedFile()
	if !ok {
		return ""
	}
	return filepath.Join(dir, status.Path)
}

func (cp *ChangesPanel) SelectedGroup() *ui.ChangesGroup {
	node := cp.Tree.Selected()
	if node == nil {
		return nil
	}
	for _, pg := range cp.PRGroups {
		if node.Label == pg.Name {
			return cp.toUIChangesGroup(&pg)
		}
	}
	_, _, _, ok := cp.parseFileNode(node)
	if ok {
		dir, _, _ := cp.SelectedFile()
		for _, g := range cp.groups {
			if g.Dir == dir {
				return &ui.ChangesGroup{
					Dir:      g.Dir,
					Name:     g.Name,
					Staged:   git.FromChanges(g.filesIn(scm.Staged)),
					Unstaged: git.FromChanges(g.filesIn(scm.WorkingTree)),
				}
			}
		}
		for _, pg := range cp.PRGroups {
			if pg.Dir == dir {
				return cp.toUIChangesGroup(&pg)
			}
		}
	}
	return nil
}

func (cp *ChangesPanel) toUIChangesGroup(pg *prGroup) *ui.ChangesGroup {
	return &ui.ChangesGroup{
		Dir:       pg.Dir,
		Name:      pg.Name,
		Unstaged:  pg.Files,
		IsPR:      true,
		PRURL:     pg.PRURL,
		PRBody:    pg.PRBody,
		PRDiffs:   pg.PRDiffs,
		PROwner:   pg.PROwner,
		PRRepo:    pg.PRRepo,
		PRBaseSHA: pg.PRBaseSHA,
		PRHeadSHA: pg.PRHeadSHA,
	}
}

func (cp *ChangesPanel) AddPRGroup(name, url, owner, repo, baseSHA, headSHA, body string, files []git.FileStatus, diffs map[string]string) {
	cp.PRGroups = append(cp.PRGroups, prGroup{
		Dir:       "pr://" + name,
		Name:      name,
		Files:     files,
		PRURL:     url,
		PRBody:    body,
		PRDiffs:   diffs,
		PROwner:   owner,
		PRRepo:    repo,
		PRBaseSHA: baseSHA,
		PRHeadSHA: headSHA,
	})
	cp.multiRoot = len(cp.groups)+len(cp.PRGroups) > 1
	cp.buildTree()
}

func (cp *ChangesPanel) RemovePRGroup(name string) {
	var kept []prGroup
	for _, pg := range cp.PRGroups {
		if pg.Name != name {
			kept = append(kept, pg)
		}
	}
	cp.PRGroups = kept
	cp.multiRoot = len(cp.groups)+len(cp.PRGroups) > 1
	cp.buildTree()
}

func (cp *ChangesPanel) RemovePRGroups() {
	cp.PRGroups = nil
	cp.multiRoot = len(cp.groups)+len(cp.PRGroups) > 1
	cp.buildTree()
}

func (cp *ChangesPanel) DiscardSelected() {
	if cp.commandContext != changesWorkingTree {
		return
	}
	node := cp.Tree.Selected()
	if _, ok := cp.folderRef(node); ok {
		cp.confirmDiscardFolder(node)
		return
	}
	dir, status, _, ok := cp.parseFileNode(node)
	if !ok || status.Group == scm.Staged {
		return
	}
	cp.confirmDiscard(dir, status)
}

func (cp *ChangesPanel) ToggleStageSelected() {
	if cp.commandContext != changesWorkingTree {
		return
	}
	node := cp.Tree.Selected()
	if node == nil {
		return
	}
	if ref, isFolder := cp.folderRef(node); isFolder {
		if ref.Staged {
			cp.unstageFolder(node)
		} else {
			cp.stageFolder(node)
		}
		return
	}
	dir, status, staged, ok := cp.parseFileNode(node)
	if !ok {
		return
	}
	if staged {
		cp.applied(cp.stagePaths(dir, true, unstagePaths(status)...))
	} else {
		cp.stageChanges(dir, []scm.Change{status})
	}
}

func (cp *ChangesPanel) OpenSelectedDiff(extended bool) {
	if cp.commandContext == changesCommitLog {
		cp.openCommitFile(cp.CommitLog.Selected(), extended)
		return
	}
	node := cp.Tree.Selected()
	if node == nil {
		return
	}
	dir, status, _, ok := cp.parseFileNode(node)
	if !ok {
		return
	}
	cp.openDiff(dir, status, extended)
}

func (cp *ChangesPanel) ActivateSelected() {
	if cp.commandContext == changesCommitLog {
		cp.openCommitLogNode(cp.CommitLog.Selected())
		return
	}
	if cp.selectedInPR() {
		cp.OpenSelectedDiff(false)
	} else {
		cp.OpenSelectedFile()
	}
}

func (cp *ChangesPanel) OpenSelectedFile() {
	if cp.OnOpenFile != nil {
		if path := cp.SelectedFullPath(); path != "" {
			cp.OnOpenFile(path)
		}
	}
}

func (cp *ChangesPanel) Groups() []ui.ChangesGroup {
	var result []ui.ChangesGroup
	for _, g := range cp.groups {
		result = append(result, ui.ChangesGroup{
			Dir:      g.Dir,
			Name:     g.Name,
			Staged:   git.FromChanges(g.filesIn(scm.Staged)),
			Unstaged: git.FromChanges(g.filesIn(scm.WorkingTree)),
		})
	}
	for _, pg := range cp.PRGroups {
		result = append(result, *cp.toUIChangesGroup(&pg))
	}
	return result
}

func (cp *ChangesPanel) ClearInput(dir string) {
	for _, g := range cp.groups {
		if g.Dir == dir {
			cp.Input.Clear()
			return
		}
	}
}
