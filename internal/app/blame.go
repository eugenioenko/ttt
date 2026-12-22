package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/view"
	"github.com/gdamore/tcell/v3"
)

const blameDelay = 150 * time.Millisecond

// blameSource keeps this decoration separate from plugin and LSP previews so
// clearing blame never drops their ghost text.
const blameSource = "git:blame"

type blameKey struct {
	Group           *ui.EditorGroupWidget
	Repo, File, EOL string
	Line            int
	Version         uint64
	Dirty           bool
	RepoState       [32]byte
}

type statusBlameState struct {
	debounce     *asynctask.Task[blameKey]
	read         *asynctask.Task[*git.BlameInfo]
	info         *git.BlameInfo
	popup        *statusBlamePopup
	hoverTooltip string
}

func (a *App) SyncBlame() {
	repoDir := a.SyncRepositoryBranch()
	buf := a.EditorGroup.ActiveBuffer()
	filePath := a.EditorGroup.ActiveFilePath()
	if repoDir == "" || buf == nil || a.EditorGroup.IsActiveVirtual() {
		a.stopBlame()
		return
	}
	if _, ok := a.Repository.gitRelativePath(repoDir, filePath); !ok {
		a.stopBlame()
		return
	}
	line, _ := a.EditorGroup.ActiveCursor()
	key := blameKey{
		Group: a.EditorGroup,
		Repo:  repoDir, File: filePath, Line: line + 1,
		Version: buf.Version(), Dirty: buf.Dirty, EOL: buf.LineEnding,
		RepoState: a.Repository.currentInputs[repoDir].identity,
	}
	if a.blame.debounce == nil {
		a.blame.debounce = NewTask[blameKey](a, asynctask.TaskOptions{Delay: blameDelay})
	}
	a.blame.debounce.ScheduleKey(key, func(context.Context) (blameKey, error) {
		return key, nil
	}, func(key blameKey, err error) {
		if err == nil {
			a.requestBlame(key)
		}
	})
	// Until the changed key reaches UI delivery, the previous blame is stale.
	if a.blame.debounce.Pending() {
		if a.blame.read != nil {
			a.blame.read.Stop()
		}
		a.clearBlame()
	} else if a.blame.info != nil && a.Settings.Editor.InlineBlame && a.blame.hoverTooltip == "" {
		a.showInlineBlame(key, a.blame.info)
	}
}

func (a *App) stopBlame() {
	if a.blame.debounce != nil {
		a.blame.debounce.Stop()
	}
	if a.blame.read != nil {
		a.blame.read.Stop()
	}
	a.clearBlame()
}

func (a *App) requestBlame(key blameKey) {
	buf := a.EditorGroup.ActiveBuffer()
	file, ok := a.Repository.gitRelativePath(key.Repo, key.File)
	if buf == nil || !ok {
		return
	}
	a.clearBlame()
	var lines []string
	if key.Dirty {
		// Snapshot on the UI goroutine before the worker can race with edits.
		lines = slices.Clone(buf.Lines)
		if buf.UTF8BOM && len(lines) > 0 {
			lines[0] = buffer.UTF8ByteOrderMark + lines[0]
		}
	}
	eol := key.EOL
	if eol == "" {
		eol = "\n"
	}
	if a.blame.read == nil {
		a.blame.read = NewTask[*git.BlameInfo](a, asynctask.TaskOptions{})
	}
	a.blame.read.Schedule(func(ctx context.Context) (*git.BlameInfo, error) {
		if lines != nil {
			return git.BlameLineContents(ctx, key.Repo, file, key.Line, strings.Join(lines, eol)), ctx.Err()
		}
		return git.BlameLine(ctx, key.Repo, file, key.Line), ctx.Err()
	}, func(info *git.BlameInfo, err error) {
		if err == nil && info != nil && a.EditorGroup == key.Group {
			a.Status.SetSegment(view.StatusSegment{
				ID: "blame", Side: "left", Priority: 200, Text: blameLabel(info), OnClick: a.showStatusBlame,
			})
			a.blame.info = info
			if a.Settings.Editor.InlineBlame {
				a.showInlineBlame(key, info)
			}
		}
	})
}

func blameLabel(info *git.BlameInfo) string {
	return fmt.Sprintf("%s, %s", info.Author, git.FormatRelativeTime(info.Time))
}

func blameTooltip(info *git.BlameInfo, mode string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s **%s**", icons.Get(mode, icons.BlameAuthor), escapeMarkdown(info.Author))
	if info.Email != "" {
		fmt.Fprintf(&b, " %s", escapeMarkdown("<"+info.Email+">"))
	}
	if info.Summary != "" {
		b.WriteString("  \n")
		b.WriteString(escapeMarkdown(info.Summary))
	}
	return b.String()
}

func (a *App) showInlineBlame(key blameKey, info *git.BlameInfo) {
	if a.EditorGroup.ActiveFilePath() != key.File {
		return
	}
	a.blame.hoverTooltip = blameTooltip(info, a.Settings.Appearance.Icons)
	icon := icons.Get(a.Settings.Appearance.Icons, icons.GitMerge)
	a.EditorGroup.SetDecorations(blameSource, key.File, []ui.Decoration{{
		StartLine:     key.Line - 1,
		EndLine:       key.Line - 1,
		GhostText:     "   " + icon + "  " + blameLabel(info),
		GhostNoExtent: true,
		GhostHover:    a.blame.hoverTooltip,
	}})
}

func (a *App) clearBlame() {
	a.dismissStatusBlame()
	a.Status.RemoveSegment("blame")
	a.blame.info = nil
	a.clearBlameDecoration()
}

func (a *App) clearBlameDecoration() {
	if a.blame.hoverTooltip == "" {
		return
	}
	a.blame.hoverTooltip = ""
	if a.hover.blame.W != 0 {
		a.DismissHover()
	}
	// A newly split group inherits the previous group's decoration sources.
	for _, group := range a.editorGroups() {
		group.ClearDecorationsSource(blameSource)
	}
}

func (a *App) blameHintAt(x, y int) (string, ui.HitRegion, bool) {
	if a.blame.hoverTooltip == "" {
		return "", ui.HitRegion{}, false
	}
	for _, group := range a.editorGroups() {
		if group == nil || !group.GetRect().Contains(x, y) {
			continue
		}
		if text, hit, ok := group.Editor.GhostHintAt(x, y); ok && text == a.blame.hoverTooltip {
			return text, hit, true
		}
	}
	return "", ui.HitRegion{}, false
}

func (a *App) newBlameHover(text string, info *git.BlameInfo, x, y int) *ui.HoverWidget {
	h := ui.NewHoverWidget(text, x, y, &a.Root.ControlModifiers)
	mode := a.Settings.Appearance.Icons
	h.Footer = info.Time.Format("Jan 2, 2006 15:04")
	h.FooterRight = info.ShortHash
	h.FooterAction = icons.Get(mode, icons.Copy)
	h.OnFooterAction = func() {
		clipboard.Set(info.Hash)
		a.StatusNotify(i18n.Text("status.shaCopiedToClipboard"))
	}
	h.Borders = a.Borders
	return h
}

type statusBlamePopup struct {
	*ui.HoverWidget
	app *App
}

func (a *App) showStatusBlame() {
	info := a.blame.info
	hit := a.StatusBar.SegmentHit("blame")
	if info == nil || hit.W == 0 || a.Root.HasModalOverlay() {
		return
	}
	a.DismissHover()
	h := a.newBlameHover(blameTooltip(info, a.Settings.Appearance.Icons), info, hit.X, hit.Y)
	a.blame.popup = &statusBlamePopup{HoverWidget: h, app: a}
	a.Root.PushOverlay(ui.Overlay{Widget: a.blame.popup})
}

func (a *App) dismissStatusBlame() {
	if a.blame.popup != nil {
		a.Root.RemoveOverlay(a.blame.popup)
		a.blame.popup = nil
	}
}

func (p *statusBlamePopup) Render(surface ui.Surface) {
	hit := p.app.StatusBar.SegmentHit("blame")
	if hit.W > 0 {
		p.AnchorX = hit.X
	}
	p.AnchorY = p.app.StatusBar.GetRect().Y
	p.HoverWidget.Render(surface)
}

func (p *statusBlamePopup) HandleEvent(ev tcell.Event) ui.EventResult {
	if p.HoverWidget.HandleEvent(ev) == ui.EventDismissed {
		p.app.dismissStatusBlame()
		if key, ok := ev.(*tcell.EventKey); ok && key.Key() != tcell.KeyEscape {
			return ui.EventIgnored
		}
	}
	return ui.EventConsumed
}
