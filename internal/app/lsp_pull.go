package app

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/lsp"
)

const pullDiagnosticsDelay = 500 * time.Millisecond

// Reopening on the same root can reuse both the epoch and version.
type pullKey struct {
	path    string
	version int
	doc     *lspDocument
}

func (d lspDocumentTarget) pullKey() pullKey {
	return pullKey{path: d.path, version: d.version, doc: d.doc}
}

type pulledDiagnostics struct {
	client *lsp.Client
	diags  []lsp.Diagnostic
	// replace is false when the existing diagnostics stand: an "unchanged"
	// report, or a server that only pushes.
	replace bool
	root    string
}

type diagnosticPulls struct {
	app        *App
	active     map[string]*asynctask.Task[pulledDiagnostics]
	background map[string]*asynctask.Task[[]backgroundPull]
	last       map[lspDocumentKey]pullKey
}

func newDiagnosticPulls(a *App) diagnosticPulls {
	return diagnosticPulls{
		app:        a,
		active:     make(map[string]*asynctask.Task[pulledDiagnostics]),
		background: make(map[string]*asynctask.Task[[]backgroundPull]),
		last:       make(map[lspDocumentKey]pullKey),
	}
}

func (dp *diagnosticPulls) closeDocument(path string) {
	maps.DeleteFunc(dp.last, func(k lspDocumentKey, _ pullKey) bool { return k.path == path })
}

func (dp *diagnosticPulls) closeDocumentServer(path, server string) {
	delete(dp.last, lspDocumentKey{path, server})
}

func (dp *diagnosticPulls) stopServer(server string) {
	dp.forgetServer(server)
	if task := dp.active[server]; task != nil {
		dp.app.releaseTask(task)
		delete(dp.active, server)
	}
	if task := dp.background[server]; task != nil {
		dp.app.releaseTask(task)
		delete(dp.background, server)
	}
}

func (a *App) ScheduleDiagnosticPull(immediate bool) {
	path, lang := a.editorPathLang()
	if path == "" || a.pulls.app == nil {
		return
	}
	for _, d := range a.lspDocumentTargets(path, lang) {
		if d.doc != nil {
			a.pulls.schedule(d, immediate)
		}
	}
}

func (dp *diagnosticPulls) schedule(d lspDocumentTarget, immediate bool) {
	a := dp.app
	task := dp.active[d.Server]
	if task == nil {
		task = NewTask[pulledDiagnostics](a, asynctask.TaskOptions{Delay: pullDiagnosticsDelay})
		dp.active[d.Server] = task
	}
	key := d.pullKey()
	manager := a.LspManager
	task.ScheduleKey(key, func(ctx context.Context) (pulledDiagnostics, error) {
		client, err := a.lspDocumentClient(ctx, manager, d)
		if err != nil || client == nil || !client.SupportsPullDiagnostics() {
			return pulledDiagnostics{}, err
		}
		diags, replace, err := client.Diagnostic(ctx, FileURI(d.path))
		return pulledDiagnostics{client: client, diags: diags, replace: replace, root: d.root}, err
	}, func(res pulledDiagnostics, err error) {
		dp.apply(d.Server, key, res, err)
	})
	if immediate {
		task.Flush()
	}
}

type LSPDiagnosticRefresh struct {
	Server string
}

type backgroundPull struct {
	key pullKey
	res pulledDiagnostics
	err error
}

type pullCandidate struct {
	key       pullKey
	sent      <-chan struct{}
	unchanged bool
	workDir   string
}

func (dp *diagnosticPulls) cancelBackground(path, lang string) {
	for _, p := range dp.app.lspProviders(path, lang) {
		if task := dp.background[p.Server]; task != nil {
			task.Stop()
		}
	}
}

func (dp *diagnosticPulls) forgetServer(server string) {
	maps.DeleteFunc(dp.last, func(k lspDocumentKey, _ pullKey) bool { return k.server == server })
}

func (dp *diagnosticPulls) refresh(server string) {
	dp.forgetServer(server)
	// An older active reply must not replace the refresh with a background
	// pull that skips the active document.
	if task := dp.active[server]; task != nil {
		task.Stop()
	}
	dp.pullOpenDocuments(server, "", true)
}

// pullOpenDocuments pulls the documents open on server other than exclude. A
// server without interFileDependencies only gets the ones that changed since
// their last applied pull.
func (dp *diagnosticPulls) pullOpenDocuments(server, exclude string, immediate bool) {
	a := dp.app
	if a == nil {
		return
	}
	var candidates []pullCandidate
	epoch := a.lspDocs.epoch(server)
	for _, d := range a.openEditorFiles() {
		if d.Path == exclude {
			continue
		}
		target := a.lspDocs.target(d.Path, server)
		if target.doc == nil {
			continue
		}
		k := target.pullKey()
		candidates = append(candidates, pullCandidate{
			key:       k,
			sent:      target.sent,
			unchanged: dp.last[lspDocumentKey{d.Path, server}] == k,
			workDir:   target.root,
		})
	}
	if len(candidates) == 0 {
		return
	}
	task := dp.background[server]
	if task == nil {
		task = NewTask[[]backgroundPull](a, asynctask.TaskOptions{Delay: pullDiagnosticsDelay})
		dp.background[server] = task
	}
	task.Schedule(func(ctx context.Context) ([]backgroundPull, error) {
		// A restart raises the epoch before stopping the server, which
		// ClientForLanguage would otherwise start again ahead of the reopen.
		if a.lspDocs.epoch(server) != epoch {
			return nil, nil
		}
		// Each root has its own client; a document must be pulled through the
		// server process that has its root registered. A root that fails to
		// initialize must not keep the other roots' documents from being pulled,
		// so its error is reported per document instead of ending the task.
		type rootClient struct {
			client *lsp.Client
			err    error
		}
		clients := make(map[string]rootClient)
		isCurrent := func(c pullCandidate) bool {
			return a.lspDocs.target(c.key.path, server).doc == c.key.doc
		}
		for _, c := range candidates {
			if !isCurrent(c) {
				continue
			}
			if _, ok := clients[c.workDir]; ok {
				continue
			}
			client, err := a.LspManager.ClientForLanguageCurrent(server, c.workDir, func() bool {
				return ctx.Err() == nil && a.lspDocs.epoch(server) == epoch
			})
			if errors.Is(err, context.Canceled) {
				clients[c.workDir] = rootClient{}
				continue
			}
			if err != nil {
				clients[c.workDir] = rootClient{err: err}
				continue
			}
			if !client.SupportsPullDiagnostics() {
				clients[c.workDir] = rootClient{}
				continue
			}
			clients[c.workDir] = rootClient{client: client}
		}
		var pulls []backgroundPull
		for _, c := range candidates {
			if err := ctx.Err(); err != nil {
				return pulls, err
			}
			if !isCurrent(c) {
				continue
			}
			root := clients[c.workDir]
			if root.err != nil {
				pulls = append(pulls, backgroundPull{key: c.key, err: root.err})
				continue
			}
			client := root.client
			if client == nil {
				continue
			}
			if c.unchanged && !client.InterFileDependencies() {
				continue
			}
			if c.sent != nil {
				select {
				case <-c.sent:
				case <-ctx.Done():
					return pulls, ctx.Err()
				}
			}
			if !isCurrent(c) {
				continue
			}
			diags, replace, err := client.Diagnostic(ctx, FileURI(c.key.path))
			if ctx.Err() != nil {
				return pulls, ctx.Err()
			}
			pulls = append(pulls, backgroundPull{key: c.key, res: pulledDiagnostics{client: client, diags: diags, replace: replace, root: c.workDir}, err: err})
		}
		return pulls, nil
	}, func(pulls []backgroundPull, err error) {
		if err != nil {
			slog.Debug("lsp background diagnostic pull failed", "server", server, "err", err)
		}
		retrigger := false
		for _, p := range pulls {
			if p.err != nil {
				slog.Debug("lsp diagnostic pull failed", "server", server, "path", p.key.path, "err", p.err)
				retrigger = retrigger || errors.Is(p.err, lsp.ErrRetriggerDiagnostic)
				continue
			}
			dp.set(server, p.key, p.res)
		}
		if retrigger {
			dp.pullOpenDocuments(server, exclude, false)
		}
	})
	if immediate {
		task.Flush()
	}
}

func (dp *diagnosticPulls) apply(server string, key pullKey, res pulledDiagnostics, err error) {
	a := dp.app
	if err != nil {
		slog.Debug("lsp diagnostic pull failed", "server", server, "path", key.path, "err", err)
		// The task keeps a failed key, which would dedupe every retry of the
		// same document version.
		if task := dp.active[server]; task != nil {
			task.Invalidate()
		}
		if errors.Is(err, lsp.ErrRetriggerDiagnostic) {
			if d := a.lspDocs.target(key.path, server); d.doc != nil && d.pullKey() == key {
				dp.schedule(d, false)
			}
		}
		return
	}
	if dp.set(server, key, res) {
		dp.pullOpenDocuments(server, key.path, true)
	}
}

func (dp *diagnosticPulls) set(server string, key pullKey, res pulledDiagnostics) bool {
	a := dp.app
	if !res.replace {
		return false
	}
	d := a.lspDocs.target(key.path, server)
	if d.doc == nil || d.pullKey() != key || d.root != res.root ||
		(res.client != nil && a.LspManager.ReadyClient(server, res.root) != res.client) {
		return false
	}
	dp.last[lspDocumentKey{key.path, server}] = key
	source := lspPullDiagnosticsSource(server)
	a.recordLSPDiagPublisher(lspDiagKey{server, source, key.path}, res.root, res.client, len(res.diags) > 0)
	for _, group := range a.editorGroups() {
		group.SetDiagnosticsSource(source, key.path, LspToUIDiagnostics(res.diags, a.lspLines(key.path)))
	}
	return true
}
