package plugin

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/gdamore/tcell/v3"
	lua "github.com/yuin/gopher-lua"
)

type PanelIcon struct {
	Plain string
	Nerd  string
}

// Resolve returns "" for a Nerd Font-only icon in plain mode, so the tab shows
// its title instead of a glyph the terminal font may lack.
func (i PanelIcon) Resolve(nerd bool) string {
	if nerd && i.Nerd != "" {
		return i.Nerd
	}
	return i.Plain
}

type SidebarRegistration struct {
	ID     string
	Title  string
	Icon   PanelIcon
	Widget *PluginPanelWidget
}

type BottomRegistration struct {
	ID     string
	Title  string
	Widget *PluginPanelWidget
}

type Manager struct {
	plugins          []*Plugin
	registry         *Registry
	pluginsDir       string
	registryPath     string
	storageDir       string
	extraDirs        []string
	systemDir        string
	systemRegistry   *Registry
	OnDiscoveryError func(path string, err error)

	SidebarPanels []SidebarRegistration
	BottomPanels  []BottomRegistration

	editorAPI   EditorAPI
	settingsAPI SettingsAPI
	networkAPI  NetworkAPI
	systemAPI   SystemAPI
	fsFactory   func(p *Plugin) FilesystemAPI
	logFactory  func(pluginName string) func(level, message string)
	appVersion  string
}

func NewManager(pluginsDir, registryPath string, extraDirs ...string) *Manager {
	return &Manager{
		pluginsDir:   pluginsDir,
		registryPath: registryPath,
		storageDir:   filepath.Join(filepath.Dir(registryPath), "state", "plugins"),
		extraDirs:    extraDirs,
	}
}

// isLinkedDir reports whether path is a symlink resolving to a directory
// outside pluginDir, so a linked plugin loads once instead of twice or not
// at all.
func isLinkedDir(path, pluginDir string) (bool, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	realDir, err := filepath.EvalSymlinks(pluginDir)
	if err != nil {
		return false, err
	}
	// Resolve both sides to absolute paths. EvalSymlinks keeps a relative path
	// relative unless a symlink target is absolute, and filepath.Rel rejects a
	// relative/absolute mix, which would read as an external target and admit
	// an internal link.
	realAbs, err := filepath.Abs(real)
	if err != nil {
		return false, err
	}
	realDirAbs, err := filepath.Abs(realDir)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(realDirAbs, realAbs)
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

func (m *Manager) LoadAll() []*Plugin {
	if err := os.MkdirAll(m.pluginsDir, 0755); err != nil {
		m.discoveryError(m.pluginsDir, err)
	}

	regPath := m.registryPath
	reg, err := LoadRegistry(regPath)
	if err != nil {
		slog.Error("load plugin registry", "error", err)
		reg = &Registry{path: regPath}
	}
	m.registry = reg
	m.loadSystemRegistry()

	var needsApproval []*Plugin
	seen := map[string]bool{}

	dirs := m.pluginDirs()
	for _, pluginDir := range dirs {
		for dir, manifest := range m.pluginManifests(pluginDir) {
			if seen[manifest.Name] {
				continue
			}
			seen[manifest.Name] = true

			p := &Plugin{
				Name:     manifest.Name,
				Dir:      dir,
				Manifest: manifest,
			}

			if err := m.rememberSource(dir, manifest.Name); err != nil {
				m.discoveryError(dir, err)
				continue
			}
			if entry := m.registry.Find(manifest.Name); entry != nil && !entry.Enabled {
				continue
			}
			regEntry, err := m.approvalFor(dir, manifest)
			if err != nil {
				m.discoveryError(dir, err)
				continue
			}
			if regEntry == nil {
				needsApproval = append(needsApproval, p)
				continue
			}

			p.Repo = regEntry.Repo
			p.RepoPath = regEntry.Path

			if !regEntry.Enabled {
				continue
			}

			diff := DiffPermissions(regEntry.Permissions, manifest.Permissions)
			if !diff.IsEmpty() {
				needsApproval = append(needsApproval, p)
				continue
			}

			granted, err := m.grant(regEntry, manifest.Permissions)
			if err != nil {
				slog.Error("persist plugin permissions", "plugin", manifest.Name, "error", err)
				continue
			}
			p.Granted = granted

			// Init reports compile failures through p.Log, so wire it first.
			if m.logFactory != nil {
				p.Log = m.logFactory(p.Name)
			}
			p.AppVersion = m.appVersion
			// Host APIs must be in place before init so plugin top-level code
			// can use them, matching the ApproveAndLoad path.
			m.wireAPIs(p)
			if err := m.initPlugin(p); err != nil {
				if m.isSystemPlugin(dir) {
					m.discoveryError(dir, err)
				}
				continue
			}

			m.plugins = append(m.plugins, p)
			m.collectRegistrations(p)
		}
	}

	return needsApproval
}

func (m *Manager) dropRegistrations(id string) {
	m.SidebarPanels = slices.DeleteFunc(m.SidebarPanels, func(reg SidebarRegistration) bool { return reg.ID == id })
	m.BottomPanels = slices.DeleteFunc(m.BottomPanels, func(reg BottomRegistration) bool { return reg.ID == id })
}

func (m *Manager) collectRegistrations(p *Plugin) {
	id := "plugin." + p.Name
	m.dropRegistrations(id)

	if p.SidebarTitle != "" && p.RenderFunc != nil {
		m.SidebarPanels = append(m.SidebarPanels, SidebarRegistration{
			ID:     id,
			Title:  p.SidebarTitle,
			Icon:   p.SidebarIcon,
			Widget: NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc),
		})
	}
	if p.BottomTitle != "" && p.BottomRenderFunc != nil {
		m.BottomPanels = append(m.BottomPanels, BottomRegistration{
			ID:     id,
			Title:  p.BottomTitle,
			Widget: NewPluginPanelWidget(p, p.BottomRenderFunc, p.BottomEventFunc),
		})
	}
}

func (m *Manager) ApproveAndLoad(p *Plugin) error {
	if m.registry != nil {
		name := p.Manifest.Name
		if name == "" {
			name = p.Name
		}
		if entry := m.registry.Find(name); entry != nil && !entry.Enabled {
			return fmt.Errorf("plugin %q is disabled: approval is stale", name)
		}
	}

	p.Granted = p.Manifest.Permissions

	var prev *RegistryEntry
	if entry := m.registry.Find(p.Manifest.Name); entry != nil {
		saved := *entry
		saved.InstalledDefaults = maps.Clone(entry.InstalledDefaults)
		prev = &saved
	}
	m.registry.AddOrUpdate(
		p.Manifest.Name,
		p.Manifest.DisplayName,
		p.Repo,
		p.RepoPath,
		p.Manifest.Version,
		p.Manifest.Permissions,
	)
	if entry := m.registry.Find(p.Manifest.Name); entry != nil {
		entry.SystemManaged = m.isSystemPlugin(p.Dir)
		entry.ExecPaths = execPathsFor(entry.ExecPaths, p.Manifest.Permissions.SystemExec)
		p.Granted.SystemExec = slices.Concat(p.Granted.SystemExec, entry.ExecPaths)
	}
	if err := m.registry.Save(); err != nil {
		slog.Error("save plugin registry", "error", err)
	}

	m.wireAPIs(p)
	p.AppVersion = m.appVersion

	if err := m.initPlugin(p); err != nil {
		return err
	}

	if err, cleanupErr := m.callInstallHook(p); err != nil {
		p.Destroy()
		if cleanupErr != nil {
			if entry := m.registry.Find(p.Name); entry != nil {
				entry.Enabled = false
			}
			return errors.Join(err, cleanupErr, m.registry.Save())
		}
		return errors.Join(fmt.Errorf("on_install: %w", err), m.revertApproval(p, prev))
	}

	m.plugins = append(m.plugins, p)
	m.collectRegistrations(p)
	return nil
}

// revertApproval undoes ApproveAndLoad's registry write so the next startup
// asks again and reruns on_install, instead of loading a plugin whose install
// never completed.
func (m *Manager) revertApproval(p *Plugin, prev *RegistryEntry) error {
	if prev != nil {
		if entry := m.registry.Find(p.Manifest.Name); entry != nil {
			*entry = *prev
		}
	} else {
		m.registry.Remove(p.Manifest.Name)
		if withinDir(m.pluginsDir, p.Dir) {
			if err := os.RemoveAll(p.Dir); err != nil {
				slog.Error("remove plugin directory", "error", err)
			}
		}
		// on_install may have written storage before failing; a later install
		// under the same name must not inherit it.
		if path, err := storagePath(m.storageDir, p.Manifest.Name); err == nil {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				slog.Error("remove plugin storage", "error", err)
			}
		}
	}
	if err := m.registry.Save(); err != nil {
		return fmt.Errorf("undo approval: %w", err)
	}
	return nil
}

func (m *Manager) RegisterDebugPlugin(p *Plugin) {
	for i, existing := range m.plugins {
		if existing.Name == p.Name {
			existing.Destroy()
			m.plugins[i] = p
			m.collectRegistrations(p)
			return
		}
	}
	m.plugins = append(m.plugins, p)
	m.collectRegistrations(p)
}

func (m *Manager) SetEditorAPI(api EditorAPI) {
	m.editorAPI = api
	for _, p := range m.plugins {
		p.Editor = api
	}
}

func (m *Manager) SetFilesystemAPI(factory func(p *Plugin) FilesystemAPI) {
	m.fsFactory = factory
	for _, p := range m.plugins {
		p.Filesystem = factory(p)
	}
}

func (m *Manager) SetSystemAPI(api SystemAPI) {
	m.systemAPI = api
	for _, p := range m.plugins {
		p.System = api
	}
}

func (m *Manager) SetNetworkAPI(api NetworkAPI) {
	m.networkAPI = api
	for _, p := range m.plugins {
		p.Network = m.networkFor(p)
	}
}

func (m *Manager) networkFor(p *Plugin) NetworkAPI {
	if n, ok := m.networkAPI.(HostCheckedNetwork); ok {
		return n.ForPlugin(func(u *url.URL) error { return p.Granted.CheckURL(u) })
	}
	return m.networkAPI
}

func (m *Manager) SetSettingsAPI(api SettingsAPI) {
	m.settingsAPI = api
	for _, p := range m.plugins {
		p.Settings = api
	}
}

func (m *Manager) SetLogFactory(factory func(pluginName string) func(level, message string)) {
	m.logFactory = factory
	for _, p := range m.plugins {
		p.Log = factory(p.Name)
	}
}

func (m *Manager) SetAppVersion(version string) {
	m.appVersion = version
	for _, p := range m.plugins {
		p.AppVersion = version
	}
}

func (m *Manager) initPlugin(p *Plugin) error {
	p.StorageDir = m.storageDir
	return p.Init()
}

func (m *Manager) StorageDir() string { return m.storageDir }

func (m *Manager) wireAPIs(p *Plugin) {
	if m.editorAPI != nil {
		p.Editor = m.editorAPI
	}
	if m.settingsAPI != nil {
		p.Settings = m.settingsAPI
	}
	if m.networkAPI != nil {
		p.Network = m.networkFor(p)
	}
	if m.systemAPI != nil {
		p.System = m.systemAPI
	}
	if m.fsFactory != nil {
		p.Filesystem = m.fsFactory(p)
	}
	if m.logFactory != nil {
		p.Log = m.logFactory(p.Name)
	}
}

func (m *Manager) DispatchKeyEvent(ev *tcell.EventKey) bool {
	for _, p := range m.plugins {
		if p.State == nil || len(p.EventListeners["key.press"]) == 0 {
			continue
		}
		tbl := keyEventToLua(p.State, ev, p.ControlModifiers)
		if p.DispatchKeyEvent(tbl) {
			return true
		}
	}
	return false
}

func (m *Manager) HasEventListeners(name string) bool {
	for _, p := range m.plugins {
		if p.State != nil && len(p.EventListeners[name]) > 0 {
			return true
		}
	}
	return false
}

func (m *Manager) DispatchEvent(name string, args ...interface{}) {
	for _, p := range m.plugins {
		if p.State == nil || len(p.EventListeners[name]) == 0 {
			continue
		}
		var largs []lua.LValue
		for _, a := range args {
			switch v := a.(type) {
			case string:
				largs = append(largs, lua.LString(v))
			case int:
				largs = append(largs, lua.LNumber(v))
			case bool:
				largs = append(largs, lua.LBool(v))
			case map[string]string:
				table := p.State.NewTable()
				for key, value := range v {
					table.RawSetString(key, lua.LString(value))
				}
				largs = append(largs, table)
			}
		}
		p.DispatchEvent(name, largs...)
	}
}

// The editor owns the tty, so a git credential prompt would hang invisibly
// instead of failing.
func remoteGitCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
}

func (m *Manager) Install(repoURL, repoPath string) (*Plugin, error) {
	if !strings.HasPrefix(repoURL, "https://") {
		return nil, fmt.Errorf("only https:// URLs are allowed for plugin install")
	}

	if repoPath != "" {
		return m.installFromSubdir(repoURL, repoPath)
	}

	name := filepath.Base(repoURL)
	name = strings.TrimSuffix(name, ".git")
	if name == "" || name == "." {
		return nil, fmt.Errorf("invalid repository URL")
	}

	targetDir := filepath.Join(m.pluginsDir, name)
	if _, err := os.Stat(targetDir); err == nil {
		return nil, fmt.Errorf("plugin %q already exists", name)
	}

	cmd := remoteGitCommand("clone", repoURL, targetDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git clone failed: %s: %s", err, strings.TrimSpace(string(out)))
	}

	manifest, err := LoadManifest(targetDir)
	if err != nil {
		_ = os.RemoveAll(targetDir)
		return nil, fmt.Errorf("invalid plugin: %w", err)
	}

	if err := prepareLanguageSources(filepath.Dir(m.registryPath), manifest); err != nil {
		_ = os.RemoveAll(targetDir)
		return nil, fmt.Errorf("prepare language source: %w", err)
	}

	return &Plugin{
		Name:     manifest.Name,
		Dir:      targetDir,
		Repo:     repoURL,
		Manifest: manifest,
	}, nil
}

// DiscardInstall only accepts a fresh, unapproved result from Install. Its
// manifest name is untrusted and must not be used to change the registry.
func (m *Manager) DiscardInstall(p *Plugin) error {
	if p == nil || !withinDir(m.pluginsDir, p.Dir) {
		return fmt.Errorf("installation is outside the plugin directory")
	}
	return os.RemoveAll(p.Dir)
}

func (m *Manager) installFromSubdir(repoURL, repoPath string) (*Plugin, error) {
	tmpDir, err := os.MkdirTemp("", "ttt-plugin-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	cmd := remoteGitCommand("clone", "--depth", "1", repoURL, tmpDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git clone failed: %s: %s", err, strings.TrimSpace(string(out)))
	}

	srcDir := filepath.Join(tmpDir, repoPath)
	if _, err := os.Stat(srcDir); os.IsNotExist(err) {
		return nil, fmt.Errorf("path %q not found in repository", repoPath)
	}

	manifest, err := LoadManifest(srcDir)
	if err != nil {
		return nil, fmt.Errorf("invalid plugin: %w", err)
	}

	targetDir := filepath.Join(m.pluginsDir, manifest.Name)
	if _, err := os.Stat(targetDir); err == nil {
		return nil, fmt.Errorf("plugin %q already exists", manifest.Name)
	}

	if err := copyDir(tmpDir, srcDir, targetDir); err != nil {
		_ = os.RemoveAll(targetDir)
		return nil, fmt.Errorf("copy plugin: %w", err)
	}

	if err := prepareLanguageSources(filepath.Dir(m.registryPath), manifest); err != nil {
		_ = os.RemoveAll(targetDir)
		return nil, fmt.Errorf("prepare language source: %w", err)
	}

	return &Plugin{
		Name:     manifest.Name,
		Dir:      targetDir,
		Repo:     repoURL,
		RepoPath: repoPath,
		Manifest: manifest,
	}, nil
}

// copyDir copies the subtree at src out of the clone at cloneRoot. Symlink
// targets outside the clone are rejected: materializing them would import
// host files into the plugin directory, past its fs.read grant.
func copyDir(cloneRoot, src, dst string) error {
	realClone, err := filepath.EvalSymlinks(cloneRoot)
	if err != nil {
		realClone = cloneRoot
	}
	return copyDirWithin(realClone, src, src, dst)
}

func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyDirWithin(cloneRoot, subtreeRoot, src, dst string) error {
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	subtreeReal, err := filepath.EvalSymlinks(subtreeRoot)
	if err != nil {
		subtreeReal = subtreeRoot
	}
	subtreeAbs, err := filepath.Abs(subtreeRoot)
	if err != nil {
		subtreeAbs = subtreeRoot
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		srcPath := filepath.Join(src, e.Name())
		dstPath := filepath.Join(dst, e.Name())
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			// Preserve the link itself: reading a directory symlink as a
			// file fails, and dereferencing changes the plugin's layout.
			// A link is only preserved verbatim when its text stays inside
			// the subtree and so does its final target; anything else in
			// the clone is materialized, since the preserved text would
			// traverse directories that are not installed.
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			resolved, resolveErr := filepath.EvalSymlinks(srcPath)
			if resolveErr == nil && !pathWithin(cloneRoot, resolved) {
				return fmt.Errorf("symlink %s targets outside the clone", srcPath)
			}
			lexical := target
			if !filepath.IsAbs(lexical) {
				lexical = filepath.Join(filepath.Dir(srcPath), lexical)
			}
			preserve := resolveErr != nil || (pathWithin(subtreeReal, resolved) && pathWithin(subtreeAbs, lexical))
			if preserve {
				if err := os.Symlink(target, dstPath); err != nil {
					return err
				}
				continue
			}
			targetInfo, err := os.Stat(srcPath)
			if err != nil {
				return err
			}
			switch {
			case targetInfo.Mode().IsRegular():
				data, err := os.ReadFile(srcPath)
				if err != nil {
					return err
				}
				if err := os.WriteFile(dstPath, data, targetInfo.Mode().Perm()); err != nil {
					return err
				}
			case targetInfo.IsDir():
				// The materialized directory becomes its own subtree root,
				// so links back into it stay links instead of recursing.
				if err := copyDirWithin(cloneRoot, resolved, resolved, dstPath); err != nil {
					return err
				}
			default:
				return fmt.Errorf("copy %s: unsupported file type %s", srcPath, targetInfo.Mode().Type())
			}
		case info.IsDir():
			if err := copyDirWithin(cloneRoot, subtreeRoot, srcPath, dstPath); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			data, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			if err := os.WriteFile(dstPath, data, info.Mode().Perm()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("copy %s: unsupported file type %s", srcPath, info.Mode().Type())
		}
	}
	return nil
}

// RunUninstallHook runs name's on_uninstall callback. A failure leaves
// whatever the plugin created outside its directory in place, so the caller
// decides whether to remove the plugin anyway.
func (m *Manager) RunUninstallHook(name string) error {
	if m.IsSystemPlugin(name) {
		return systemManagedError()
	}
	p := m.FindPlugin(name)
	if p != nil {
		if err := hookError(p.CallLuaFunc(p.UninstallFunc)); err != nil {
			return err
		}
	}
	if entry := m.registry.Find(name); entry != nil {
		return m.removeDefaults(entry.InstalledDefaults)
	}
	return nil
}

func (m *Manager) Uninstall(name string) error {
	if m.IsSystemPlugin(name) {
		return systemManagedError()
	}
	for i, p := range m.plugins {
		if p.Name == name {
			p.Destroy()
			m.plugins = append(m.plugins[:i], m.plugins[i+1:]...)
			break
		}
	}

	dir := filepath.Join(m.pluginsDir, name)
	if err := os.RemoveAll(dir); err != nil {
		slog.Error("remove plugin directory", "error", err)
	}
	if path, err := storagePath(m.storageDir, name); err == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Error("remove plugin storage", "error", err)
		}
	}

	m.registry.Remove(name)
	if err := m.registry.Save(); err != nil {
		slog.Error("save plugin registry", "error", err)
	}

	for i, reg := range m.SidebarPanels {
		if reg.ID == "plugin."+name {
			m.SidebarPanels = append(m.SidebarPanels[:i], m.SidebarPanels[i+1:]...)
			break
		}
	}
	for i, reg := range m.BottomPanels {
		if reg.ID == "plugin."+name {
			m.BottomPanels = append(m.BottomPanels[:i], m.BottomPanels[i+1:]...)
			break
		}
	}

	return nil
}

// DenyPlugin permanently stops a pending plugin from prompting for approval.
// A plugin ttt freshly cloned into pluginsDir (not yet in the registry) is
// deleted outright so it leaves no trace. Anything else — a workspace-local
// plugin, or one already tracked in the registry — is recorded as disabled so
// LoadAll skips it on the next launch instead of re-prompting forever (#358).
func (m *Manager) DenyPlugin(p *Plugin) error {
	if p == nil {
		return nil
	}
	var entry *RegistryEntry
	if m.registry != nil {
		entry = m.registry.Find(p.Name)
	}
	if entry == nil && withinDir(m.pluginsDir, p.Dir) {
		if err := os.RemoveAll(p.Dir); err != nil {
			return fmt.Errorf("remove denied plugin: %w", err)
		}
		return nil
	}
	if m.registry == nil {
		return nil
	}
	// Denied additions must not become grants, and dropped permissions must
	// require fresh approval if requested again.
	var approved PermissionSet
	if entry != nil {
		approved = IntersectPermissions(entry.Permissions, p.Manifest.Permissions)
	}
	inherited := entry != nil && entry.SystemApproval
	m.registry.AddOrUpdate(p.Manifest.Name, p.Manifest.DisplayName, p.Repo, p.RepoPath, p.Manifest.Version, approved)
	m.registry.Find(p.Manifest.Name).SystemApproval = inherited
	m.registry.Find(p.Manifest.Name).SystemManaged = m.isSystemPlugin(p.Dir)
	m.registry.SetEnabled(p.Manifest.Name, false)
	return m.registry.Save()
}

// withinDir reports whether child lives inside parent (not equal to it, not an
// escape via ..). Used to confine deny-deletion to ttt's own plugins dir.
func withinDir(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// PluginUpdate carries an update from Fetch, which may run off the UI goroutine,
// to ApplyUpdate, which replaces the plugin's Lua state and must run on it.
type PluginUpdate struct {
	err       error
	name      string
	dir       string
	repo      string
	repoPath  string
	manifest  Manifest
	sourceDir string
}

func (m *Manager) PrepareUpdate(name string) *PluginUpdate {
	u := &PluginUpdate{name: name, dir: filepath.Join(m.pluginsDir, name), sourceDir: filepath.Dir(m.registryPath)}
	if m.IsSystemPlugin(name) {
		u.err = systemManagedError()
	}
	if m.registry != nil {
		if entry := m.registry.Find(name); entry != nil {
			u.repo, u.repoPath = entry.Repo, entry.Path
		}
	}
	return u
}

func (u *PluginUpdate) Name() string { return u.name }

func (u *PluginUpdate) Fetch() error {
	if u.err != nil {
		return u.err
	}
	if _, err := os.Stat(u.dir); os.IsNotExist(err) {
		return fmt.Errorf("plugin %q not found", u.name)
	}
	if u.repoPath != "" {
		return u.fetchFromClone()
	}
	checkout, err := isGitCheckout(u.dir)
	if err != nil {
		return err
	}
	if !checkout {
		if u.repo == "" {
			return errors.New(i18n.Text("plugins.updateNotInstalledFromRepo"))
		}
		return u.fetchFromClone()
	}

	cmd := remoteGitCommand("-C", u.dir, "pull")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git pull failed: %s: %s", err, strings.TrimSpace(string(out)))
	}

	manifest, err := LoadManifest(u.dir)
	if err != nil {
		return fmt.Errorf("invalid manifest after update: %w", err)
	}
	if err := prepareLanguageSources(u.sourceDir, manifest); err != nil {
		return fmt.Errorf("prepare language source: %w", err)
	}
	u.manifest = manifest
	return nil
}

func (u *PluginUpdate) fetchFromClone() error {
	if u.repo == "" {
		return fmt.Errorf("plugin %q has no repository URL", u.name)
	}

	var manifest Manifest
	if err := replacePluginDirectory(u.dir, func(next string) error {
		var err error
		manifest, err = u.stageClone(next)
		return err
	}); err != nil {
		return err
	}
	u.manifest = manifest
	return nil
}

func (u *PluginUpdate) stageClone(next string) (Manifest, error) {
	// Install root checkouts as Git created them, including modes and symlinks.
	cloneDir := next
	if u.repoPath != "" {
		cloneDir = filepath.Join(filepath.Dir(next), "clone")
	}
	cmd := remoteGitCommand("clone", "--depth", "1", u.repo, cloneDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return Manifest{}, fmt.Errorf("git clone failed: %s: %s", err, strings.TrimSpace(string(out)))
	}

	srcDir := filepath.Join(cloneDir, u.repoPath)
	manifest, err := LoadManifest(srcDir)
	if err != nil {
		return Manifest{}, fmt.Errorf("invalid manifest after update: %w", err)
	}

	if err := prepareLanguageSources(u.sourceDir, manifest); err != nil {
		return Manifest{}, fmt.Errorf("prepare language source: %w", err)
	}

	if u.repoPath != "" {
		if err := copyDir(cloneDir, srcDir, next); err != nil {
			return Manifest{}, fmt.Errorf("stage plugin files: %w", err)
		}
	}
	return manifest, nil
}

// ApplyUpdate loads the update into a new Plugin, so panels and async callbacks
// still bound to the old one find it unloaded instead of running in the new state.
func (m *Manager) ApplyUpdate(u *PluginUpdate) (*Plugin, bool, error) {
	regEntry := m.registry.Find(u.name)
	if regEntry == nil {
		return &Plugin{Name: u.manifest.Name, Dir: u.dir, Repo: u.repo, RepoPath: u.repoPath, Manifest: u.manifest}, true, nil
	}

	idx := slices.IndexFunc(m.plugins, func(p *Plugin) bool { return p.Name == u.name })

	diff := DiffPermissions(regEntry.Permissions, u.manifest.Permissions)
	if !diff.IsEmpty() {
		if idx >= 0 {
			m.plugins[idx].Destroy()
			m.plugins = slices.Delete(m.plugins, idx, idx+1)
		}
		return &Plugin{Name: u.manifest.Name, Dir: u.dir, Repo: u.repo, RepoPath: u.repoPath, Manifest: u.manifest}, true, nil
	}

	// Persist the version and grants together before destroying the running plugin.
	granted, err := m.grantVersion(regEntry, u.manifest.Permissions, u.manifest.Version)
	if err != nil {
		return nil, false, err
	}
	if idx < 0 {
		return &Plugin{Name: u.name, Dir: u.dir, Repo: u.repo, RepoPath: u.repoPath, Manifest: u.manifest}, false, nil
	}

	old := m.plugins[idx]
	old.Destroy()
	p := &Plugin{
		Name:     old.Name,
		Dir:      old.Dir,
		Repo:     old.Repo,
		RepoPath: old.RepoPath,
		Manifest: u.manifest,
		Granted:  granted,
	}
	m.wireAPIs(p)
	p.AppVersion = m.appVersion
	m.plugins[idx] = p
	if err := m.initPlugin(p); err != nil {
		m.dropRegistrations("plugin." + p.Name)
		return nil, false, err
	}
	m.collectRegistrations(p)
	return p, false, nil
}

func (m *Manager) SetEnabled(name string, enabled bool) (*Plugin, error) {
	m.registry.SetEnabled(name, enabled)
	if err := m.registry.Save(); err != nil {
		return nil, err
	}

	if !enabled {
		for i, p := range m.plugins {
			if p.Name == name {
				p.Destroy()
				m.plugins = append(m.plugins[:i], m.plugins[i+1:]...)
				break
			}
		}
		return nil, nil
	}

	dir, manifest, err := m.findManifest(name)
	if err != nil {
		return nil, err
	}
	regEntry, err := m.approvalFor(dir, manifest)
	if err != nil {
		return nil, err
	}
	if regEntry == nil {
		return &Plugin{Name: manifest.Name, Dir: dir, Manifest: manifest}, nil
	}

	idx := slices.IndexFunc(m.plugins, func(p *Plugin) bool { return p.Name == name })

	granted, err := m.grant(regEntry, manifest.Permissions)
	if err != nil {
		return nil, err
	}

	p := &Plugin{
		Name:     manifest.Name,
		Dir:      dir,
		Repo:     regEntry.Repo,
		RepoPath: regEntry.Path,
		Manifest: manifest,
		Granted:  granted,
	}

	diff := DiffPermissions(regEntry.Permissions, manifest.Permissions)
	if !diff.IsEmpty() {
		if idx >= 0 {
			m.plugins[idx].Destroy()
			m.plugins = slices.Delete(m.plugins, idx, idx+1)
		}
		return p, nil
	}

	if idx >= 0 {
		m.plugins[idx].Destroy()
		m.plugins = slices.Delete(m.plugins, idx, idx+1)
	}

	m.wireAPIs(p)
	p.AppVersion = m.appVersion
	if err := m.initPlugin(p); err != nil {
		return nil, err
	}

	m.plugins = append(m.plugins, p)
	m.collectRegistrations(p)
	return p, nil
}

// grant returns the approved permissions the manifest still declares. A
// dropped permission is removed from the registry so asking for it again
// needs approval. The reduction is only real once it is on disk, so a
// failed save is reported and the in-memory entry keeps its old permissions:
// otherwise a retry would see the reduced grant already applied and skip the
// save, leaving the dropped permission in the registry forever.
func (m *Manager) grant(entry *RegistryEntry, declared PermissionSet) (PermissionSet, error) {
	return m.grantVersion(entry, declared, entry.Version)
}

func (m *Manager) grantVersion(entry *RegistryEntry, declared PermissionSet, version string) (PermissionSet, error) {
	granted := IntersectPermissions(entry.Permissions, declared)
	paths := execPathsFor(entry.ExecPaths, granted.SystemExec)
	previous := *entry
	entry.Version = version
	if !entry.SystemApproval {
		entry.Permissions, entry.ExecPaths = granted, paths
	}
	if !reflect.DeepEqual(*entry, previous) {
		if err := m.registry.Save(); err != nil {
			*entry = previous
			return PermissionSet{}, fmt.Errorf("persist plugin state for %q: %w", entry.Name, err)
		}
	}
	granted.SystemExec = slices.Concat(granted.SystemExec, paths)
	return granted, nil
}

// GrantExecPath records the user's approval for p to run path and applies
// it to the running plugin.
func (m *Manager) GrantExecPath(p *Plugin, path string) error {
	if err := p.Granted.CheckExecPathRequest(path); err != nil {
		return err
	}
	var entry *RegistryEntry
	if m.registry != nil {
		entry = m.registry.Find(p.Name)
	}
	if entry == nil {
		return fmt.Errorf("plugin %q is not installed", p.Name)
	}
	if !slices.Contains(entry.ExecPaths, path) {
		entry.ExecPaths = append(entry.ExecPaths, path)
		if err := m.registry.Save(); err != nil {
			entry.ExecPaths = entry.ExecPaths[:len(entry.ExecPaths)-1]
			return fmt.Errorf("persist system.exec path for %q: %w", p.Name, err)
		}
	}
	if p.Granted.CheckExec(path) != nil {
		p.Granted.SystemExec = slices.Concat(p.Granted.SystemExec, []string{path})
	}
	return nil
}

func (m *Manager) Reload(name string) (*Plugin, error) {
	var old *Plugin
	var idx int
	for i, p := range m.plugins {
		if p.Name == name {
			old = p
			idx = i
			break
		}
	}
	if old == nil {
		return nil, fmt.Errorf("plugin %q not loaded", name)
	}

	granted := old.Granted
	repo := old.Repo
	repoPath := old.RepoPath
	dir := old.Dir
	logFn := old.Log

	old.Destroy()

	manifest, err := LoadManifest(dir)
	if err != nil {
		m.plugins = append(m.plugins[:idx], m.plugins[idx+1:]...)
		return nil, fmt.Errorf("reload manifest: %w", err)
	}

	regEntry, err := m.approvalFor(dir, manifest)
	if err != nil {
		m.plugins = append(m.plugins[:idx], m.plugins[idx+1:]...)
		return nil, err
	}
	if local := m.registry.Find(name); regEntry == nil && local != nil && local.SystemApproval {
		m.plugins = append(m.plugins[:idx], m.plugins[idx+1:]...)
		return nil, fmt.Errorf("plugin %q requires approval", name)
	}
	if regEntry != nil {
		reduced, err := m.grant(regEntry, manifest.Permissions)
		if err != nil {
			m.plugins = append(m.plugins[:idx], m.plugins[idx+1:]...)
			return nil, err
		}
		granted = reduced
	}

	p := &Plugin{
		Name:     manifest.Name,
		Dir:      dir,
		Repo:     repo,
		RepoPath: repoPath,
		Manifest: manifest,
		Granted:  granted,
		Log:      logFn,
	}

	if err := m.initPlugin(p); err != nil {
		m.plugins = append(m.plugins[:idx], m.plugins[idx+1:]...)
		return nil, fmt.Errorf("reload init: %w", err)
	}

	m.plugins[idx] = p

	for i := len(m.SidebarPanels) - 1; i >= 0; i-- {
		if m.SidebarPanels[i].ID == "plugin."+name {
			m.SidebarPanels = append(m.SidebarPanels[:i], m.SidebarPanels[i+1:]...)
		}
	}
	for i := len(m.BottomPanels) - 1; i >= 0; i-- {
		if m.BottomPanels[i].ID == "plugin."+name {
			m.BottomPanels = append(m.BottomPanels[:i], m.BottomPanels[i+1:]...)
		}
	}
	m.collectRegistrations(p)

	return p, nil
}

func (m *Manager) PluginsDir() string {
	return m.pluginsDir
}

func (m *Manager) Registry() *Registry {
	return m.registry
}

func (m *Manager) InstalledPluginNames() []string {
	if m.registry == nil {
		return nil
	}
	var names []string
	for _, e := range m.registry.Entries {
		names = append(names, e.Name)
	}
	return names
}

func (m *Manager) FindPlugin(name string) *Plugin {
	for _, p := range m.plugins {
		if p.Name == name {
			return p
		}
	}
	return nil
}

func (m *Manager) Shutdown() {
	for _, p := range m.plugins {
		p.Destroy()
	}
}

func (m *Manager) Plugins() []*Plugin {
	return m.plugins
}

func (m *Manager) PluginCount() int {
	return len(m.plugins)
}
