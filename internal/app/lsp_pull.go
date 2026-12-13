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

func (a *App) ScheduleDiagnosticPull(immediate bool) {
	path, lang := a.editorPathLang()
	if path == "" || a.diagPull == nil {
		return
	}
	for _, d := range a.lspDocumentTargets(path, lang) {
		if d.doc != nil {
			a.scheduleProviderPull(d, immediate)
		}
	}
}

func (a *App) scheduleProviderPull(d lspDocumentTarget, immediate bool) {
	task := a.diagPull[d.Server]
	if task == nil {
		task = NewTask[pulledDiagnostics](a, asynctask.TaskOptions{Delay: pullDiagnosticsDelay})
		a.diagPull[d.Server] = task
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
		a.applyPulledDiagnostics(d.Server, key, res, err)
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

func (a *App) backgroundPullTask(server string) *asynctask.Task[[]backgroundPull] {
	if a.diagBackground == nil {
		return nil
	}
	task := a.diagBackground[server]
	if task == nil {
		task = NewTask[[]backgroundPull](a, asynctask.TaskOptions{Delay: pullDiagnosticsDelay})
		a.diagBackground[server] = task
	}
	return task
}

func (a *App) cancelBackgroundPull(path, lang string) {
	for _, p := range a.lspProviders(path, lang) {
		if task := a.diagBackground[p.Server]; task != nil {
			task.Stop()
		}
	}
}

func (a *App) forgetServerPulls(server string) {
	maps.DeleteFunc(a.lastPulled, func(k lspDocumentKey, _ pullKey) bool { return k.server == server })
}

func (a *App) handleDiagnosticRefresh(server string) {
	a.forgetServerPulls(server)
	// An older active reply must not replace the refresh with a background
	// pull that skips the active document.
	if task := a.diagPull[server]; task != nil {
		task.Stop()
	}
	a.pullOpenDocuments(server, "", true)
}

// pullOpenDocuments pulls the documents open on server other than exclude. A
// server without interFileDependencies only gets the ones that changed since
// their last applied pull.
func (a *App) pullOpenDocuments(server, exclude string, immediate bool) {
	task := a.backgroundPullTask(server)
	if task == nil {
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
			unchanged: a.lastPulled[lspDocumentKey{d.Path, server}] == k,
			workDir:   target.root,
		})
	}
	if len(candidates) == 0 {
		return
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
		for _, c := range candidates {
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
			a.setPulledDiagnostics(server, p.key, p.res)
		}
		if retrigger {
			a.pullOpenDocuments(server, exclude, false)
		}
	})
	if immediate {
		task.Flush()
	}
}

func (a *App) applyPulledDiagnostics(server string, key pullKey, res pulledDiagnostics, err error) {
	if err != nil {
		slog.Debug("lsp diagnostic pull failed", "server", server, "path", key.path, "err", err)
		// The task keeps a failed key, which would dedupe every retry of the
		// same document version.
		if task := a.diagPull[server]; task != nil {
			task.Invalidate()
		}
		if errors.Is(err, lsp.ErrRetriggerDiagnostic) {
			if d := a.lspDocs.target(key.path, server); d.doc != nil && d.pullKey() == key {
				a.scheduleProviderPull(d, false)
			}
		}
		return
	}
	if a.setPulledDiagnostics(server, key, res) {
		a.pullOpenDocuments(server, key.path, true)
	}
}

func (a *App) setPulledDiagnostics(server string, key pullKey, res pulledDiagnostics) bool {
	if !res.replace {
		return false
	}
	d := a.lspDocs.target(key.path, server)
	if d.doc == nil || d.pullKey() != key || d.root != res.root ||
		(res.client != nil && a.LspManager.ReadyClient(server, res.root) != res.client) {
		return false
	}
	a.lastPulled[lspDocumentKey{key.path, server}] = key
	source := lspPullDiagnosticsSource(server)
	a.recordLSPDiagRoot(server, source, key.path, res.root, len(res.diags) > 0)
	for _, group := range a.editorGroups() {
		group.SetDiagnosticsSource(source, key.path, LspToUIDiagnostics(res.diags, a.lspLines(key.path)))
	}
	return true
}
