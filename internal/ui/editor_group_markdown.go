package ui

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type markdownPreviewWidget struct {
	*widgets.ScrollViewWidget
	markdown *widgets.MarkdownWidget
	version  uint64
}

func (p *markdownPreviewWidget) SetFocused(focused bool) {
	p.ScrollViewWidget.SetFocused(focused)
	p.markdown.SetFocused(focused)
}

func (p *markdownPreviewWidget) CopyTextSelection() bool {
	return p.markdown.CopyTextSelection()
}

func (p *markdownPreviewWidget) SelectAllText() { p.markdown.SelectAllText() }

func (g *EditorGroupWidget) canPreviewMarkdown() bool {
	return canPreviewMarkdownTab(g.activeTab())
}

func canPreviewMarkdownTab(t *editorTab) bool {
	return t != nil && t.Buf != nil && t.Content == nil && t.Diff == nil && t.Merge == nil &&
		!t.Virtual && highlight.DetectLanguageID(t.FilePath, nil) == "markdown"
}

func (g *EditorGroupWidget) ShowMarkdownSource() {
	if t := g.activeTab(); t != nil && t.previewView != nil {
		g.CancelPointerCapture()
		t.previewView.SetFocused(false)
		t.previewView = nil
		g.syncTabs()
		g.focusActiveContent()
	}
}

func (g *EditorGroupWidget) ToggleMarkdownPreview() {
	if !g.canPreviewMarkdown() {
		return
	}
	g.CancelPointerCapture()
	g.saveMultiState()
	t := g.activeTab()
	if t.previewView != nil {
		t.previewView.SetFocused(false)
		t.previewView = nil
	} else {
		g.createMarkdownPreview(t)
	}
	g.Autocomplete, g.Hover, g.SignatureHelp = nil, nil, nil
	g.syncTabs()
	g.focusActiveContent()
	if g.OnMarkdownPreviewChange != nil {
		g.OnMarkdownPreviewChange(t.previewView != nil)
	}
}

func (g *EditorGroupWidget) syncMarkdownPreview() {
	if !g.canPreviewMarkdown() {
		if t := g.activeTab(); t != nil {
			t.previewView = nil
		}
		g.TabBar.PreviewButton = nil
		return
	}
	if g.TabBar.PreviewButton == nil {
		g.TabBar.PreviewButton = NewMoreButtonWidget()
		g.TabBar.PreviewButton.OnClick = func(int, int) { g.ToggleMarkdownPreview() }
	}
	button := g.TabBar.PreviewButton
	button.Icons = g.TabBar.Icons
	button.Icon = icons.Preview
	g.TabBar.PreviewHint = i18n.Text("tabbar.showMarkdownPreview")
	if p := g.activeTab().previewView; p != nil {
		button.Icon = icons.Source
		g.TabBar.PreviewHint = i18n.Text("tabbar.showMarkdownSource")
		p.markdown.ControlModifiers = g.ControlModifiers
		p.markdown.SetMaxWidth(g.MarkdownMaxWidth)
		if t := g.activeTab(); p.version != t.Buf.Version() {
			p.markdown.SetContent(strings.Join(t.Buf.Lines, "\n"))
			p.version = t.Buf.Version()
		}
	}
}

func (g *EditorGroupWidget) ActiveMarkdownPreview() *widgets.MarkdownWidget {
	if t := g.activeTab(); t != nil && t.previewView != nil {
		g.syncMarkdownPreview()
		if t.previewView != nil {
			return t.previewView.markdown
		}
	}
	return nil
}

func (g *EditorGroupWidget) restoreMarkdownPreview(t *editorTab) {
	if canPreviewMarkdownTab(t) && g.MarkdownPreviewDefault != nil && g.MarkdownPreviewDefault() {
		g.createMarkdownPreview(t)
	}
}

func (g *EditorGroupWidget) createMarkdownPreview(t *editorTab) {
	md := widgets.NewMarkdownWidget()
	md.ControlModifiers = g.ControlModifiers
	md.Box.PaddingLeft = 2
	md.SetContent(strings.Join(t.Buf.Lines, "\n"))
	sv := widgets.NewScrollViewWidget(md)
	sv.SetRect(g.ContentRect())
	sv.KeyScroll = true
	md.SetScrollParent(sv)
	t.previewView = &markdownPreviewWidget{ScrollViewWidget: sv, markdown: md, version: t.Buf.Version()}
}
