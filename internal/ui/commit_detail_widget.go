package ui

import (
	"fmt"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"maps"
	"path/filepath"
	"strconv"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/markdown"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

// CommitDetailFile is one file section in a commit detail view. Files remain in
// the order Git reports them; a failed or hunk-less diff still gets a heading
// and an explanatory row so a touched path never silently disappears.
type CommitDetailFile struct {
	Status          string
	Path            string
	OldPath         string
	Stage           CommitDetailStage
	Boundary        CommitDetailBoundary
	Group           string
	ConflictSources []string
	ConflictID      string
	// ConflictCode marks a two-way resolution view between the preferred
	// available conflict stage and the worktree, not a full three-way merge view.
	ConflictCode string
	ContentKind  CommitDetailContentKind
	Diff         diff.FileDiff
	Error        string

	FullFileState CommitDetailFullFileState
	FullFileErr   string

	view         *DiffEditorWidget
	oldLines     []string
	newLines     []string
	expandedGaps map[int]bool
	pendingGap   int
}

type CommitDetailBoundary uint8

const (
	CommitDetailBoundaryNone CommitDetailBoundary = iota
	CommitDetailBoundaryHeadToIndex
	CommitDetailBoundaryIndexToWorktree
	CommitDetailBoundaryConflictToWorktree
)

type CommitDetailStage uint8

const (
	CommitDetailStageNone CommitDetailStage = iota
	CommitDetailStageStaged
	CommitDetailStageUnstaged
	CommitDetailStageMixed
	CommitDetailStageConflict
	CommitDetailStageWorkingCopy
)

type CommitDetailContentKind uint8

const (
	CommitDetailContentText CommitDetailContentKind = iota
	CommitDetailContentBinary
	CommitDetailContentEmpty
)

type CommitDetailFullFileState uint8

const (
	CommitDetailFullFileIdle CommitDetailFullFileState = iota
	CommitDetailFullFileLoading
	CommitDetailFullFileLoaded
	CommitDetailFullFileFailed
)

type commitDetailRowKind uint8

const (
	commitDetailMessageHeaderRow commitDetailRowKind = iota
	commitDetailHeaderDividerRow
	commitDetailMetadataRow
	commitDetailSummaryRow
	commitDetailMessageRow
	commitDetailSpacerRow
	commitDetailHeadingRow
	commitDetailNoticeRow
	commitDetailDiffRow
)

type commitDetailRow struct {
	kind      commitDetailRowKind
	text      string
	bold      bool
	danger    bool
	fileIndex int
	markdown  markdown.Line
	styles    []term.Style
}

// commitDetailVisualRow is one screen row. A file's diff is a single logical
// row drawn by that file's diff widget; offset is the row within it.
type commitDetailVisualRow struct {
	row         int
	leftStart   int
	messageEnd  int
	messageText string
	// prefix counts the leading runes of messageText that repeat a wrapped
	// markdown line's indent or quote bar and have no source offset.
	prefix       int
	offset       int
	continuation bool
}

type commitDetailControl struct {
	rect      Rect
	fileIndex int
}

type commitDetailPreservedSelection struct {
	key  string
	mark diffSelectionMark
}

// CommitDetailWidget renders an entire commit as one virtualized scrollable
// document. It owns one vertical viewport; each file's diff is a
// DiffEditorWidget asked to draw only the rows of it that are on screen.
type CommitDetailWidget struct {
	BaseWidget
	Dir            string
	Ref            string
	Short          string
	Incarnation    uint64
	Loading        bool
	Error          string
	Header         string
	LoadingText    string
	CurrentChanges bool
	RefreshError   string
	hasDetail      bool

	Message      string
	Metadata     string
	Files        []CommitDetailFile
	EmptyMessage string

	messageSource    string
	messageRows      []commitDetailRow
	markdownMaxWidth int
	mouseScrollLines int
	messageMaxLineW  int
	maxLeftCol       int

	SyntaxHighlight                  bool
	Icons                            string
	TopLine                          int
	LeftCol                          int
	wrapMode                         DiffWrapMode
	wrapExplicit                     bool
	mode                             DiffMode
	modeExplicit                     bool
	contextMode                      DiffContextMode
	contextExplicit                  bool
	highContrast                     bool
	emphasizeGaps                    bool
	signs                            bool
	signsColor                       bool
	gutterHighlight                  bool
	colorNumbers                     bool
	disableFirstIndentGuideHighlight bool
	indentGuides                     bool
	fullLineSelection                bool
	chevronCollapsed                 rune
	chevronExpanded                  rune
	gutterStyle                      string
	collapsedFiles                   []bool
	focused                          bool
	keyboardDisclosure               bool
	selectedDisclosure               detailDisclosure

	rows            []commitDetailRow
	visualRows      []commitDetailVisualRow
	visualRowsW     int
	totalVisualRows int
	maxLineW        int
	gutterW         int
	viewH           int
	scrollbar       Scrollbar
	hscrollbar      HScrollbar
	rhscroll        HScrollbar

	// Render owns these layout values. Mouse hit-testing and sticky-heading
	// controls reuse them rather than trying to reconstruct the viewport.
	layoutViewW      int
	layoutLeftStart  int
	layoutLeftW      int
	layoutRightStart int
	layoutRightW     int
	fileControls     []commitDetailControl
	topControl       Rect
	stickyRect       Rect
	stickyControl    commitDetailControl

	// Selection positions point into logical rows and original, unwrapped
	// text. They cover message, heading, and notice rows; a selection inside a
	// file's diff belongs to that file's diff widget.
	selecting         bool
	hasSelection      bool
	selection         diffTextSelection
	lastClickTime     time.Time
	lastClickPos      diffSelPos
	primaryPressed    bool
	disclosurePressed bool
	capturedFile      int
	divider           mergeDivider
	// navFile and navRow hold the position navigation last moved to. They are
	// the answer to "where am I" only while the viewport has not moved since:
	// the viewport alone cannot answer when the diff is shorter than the view,
	// because TopLine stays 0 then. Any scroll clears navValid so the visible
	// position wins again.
	navFile  int
	navRow   int
	navValid bool

	OnFetchContext     func(fileIndex int, file CommitDetailFile)
	OnClose            func()
	configurePaneLinks func(*EditorPaneWidget, string)
}

func NewCommitDetailWidget(dir, ref, short string, syntaxHighlight bool) *CommitDetailWidget {
	return &CommitDetailWidget{
		Dir:              dir,
		Ref:              ref,
		Short:            short,
		Loading:          true,
		Header:           i18n.Text("changes.commitMessage"),
		LoadingText:      i18n.Format("changes.loadingCommit", i18n.Args{"short": short}),
		SyntaxHighlight:  syntaxHighlight,
		signs:            false,
		signsColor:       true,
		gutterHighlight:  true,
		capturedFile:     -1,
		navFile:          -1,
		markdownMaxWidth: 80,
		mouseScrollLines: config.DefaultMouseScrollLines,
	}
}

func NewCurrentChangesWidget(dir string, syntaxHighlight bool) *CommitDetailWidget {
	return &CommitDetailWidget{
		Dir:              dir,
		Ref:              "working-tree",
		markdownMaxWidth: 80,
		mouseScrollLines: config.DefaultMouseScrollLines,
		Loading:          true,
		Header:           i18n.Text("changes.currentChangesHeading"),
		LoadingText:      i18n.Text("changes.loadingCurrentChanges"),
		CurrentChanges:   true,
		SyntaxHighlight:  syntaxHighlight,
		signs:            false,
		signsColor:       true,
		gutterHighlight:  true,
		capturedFile:     -1,
	}
}

func CommitDetailFileWithContent(file CommitDetailFile, oldLines, newLines []string) CommitDetailFile {
	file.oldLines = append([]string(nil), oldLines...)
	file.newLines = append([]string(nil), newLines...)
	file.FullFileState = CommitDetailFullFileLoaded
	return file
}

func (d *CommitDetailWidget) Focusable() bool { return true }

func (d *CommitDetailWidget) Close() {
	for i := range d.Files {
		if v := d.Files[i].view; v != nil {
			v.Close()
		}
	}
	if d.OnClose == nil {
		return
	}
	onClose := d.OnClose
	d.OnClose = nil
	onClose()
}

func (d *CommitDetailWidget) SetDiffHighContrast(enabled bool) {
	d.highContrast = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) DiffHighContrast() bool { return d.highContrast }

func (d *CommitDetailWidget) SetDiffCollapsedEmphasis(enabled bool) {
	d.emphasizeGaps = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) SetDiffSigns(enabled bool) {
	d.signs = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) SetFileIconMode(mode string) {
	if d.Icons == mode {
		return
	}
	d.Icons = mode
	d.rebuildRows()
	d.clampScroll()
}

func (d *CommitDetailWidget) SetChevrons(collapsed, expanded rune) {
	d.chevronCollapsed, d.chevronExpanded = collapsed, expanded
	d.applyViewOptions()
}

func (d *CommitDetailWidget) chevron(collapsed bool) rune {
	if collapsed {
		if d.chevronCollapsed != 0 {
			return d.chevronCollapsed
		}
		return icons.Rune(icons.ChevronRight)
	}
	if d.chevronExpanded != 0 {
		return d.chevronExpanded
	}
	return icons.Rune(icons.ChevronDown)
}

func (d *CommitDetailWidget) SetDiffSignsColor(enabled bool) {
	d.signsColor = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) SetDiffGutterHighlight(enabled bool) {
	d.gutterHighlight = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) SetIndentGuides(enabled bool) {
	d.indentGuides = enabled
	for i := range d.Files {
		if d.Files[i].view != nil {
			d.Files[i].view.SetIndentGuides(enabled)
		}
	}
}

func (d *CommitDetailWidget) SetHighlightFirstIndentGuide(enabled bool) {
	d.disableFirstIndentGuideHighlight = !enabled
	for i := range d.Files {
		if d.Files[i].view != nil {
			d.Files[i].view.SetHighlightFirstIndentGuide(enabled)
		}
	}
}

func (d *CommitDetailWidget) SetFullLineSelection(enabled bool) {
	d.fullLineSelection = enabled
	for i := range d.Files {
		if d.Files[i].view != nil {
			d.Files[i].view.SetFullLineSelection(enabled)
		}
	}
}

func (d *CommitDetailWidget) SetDiffColorGutterNumbers(enabled bool) {
	d.colorNumbers = enabled
	d.applyViewOptions()
}

func (d *CommitDetailWidget) setGutterStyle(style string) {
	if d.gutterStyle == style {
		return
	}
	d.gutterStyle = style
	for i := range d.Files {
		if v := d.Files[i].view; v != nil {
			v.setGutterStyle(style)
		}
	}
	d.visualRowsW = -1
}

func (d *CommitDetailWidget) applyViewOptions() {
	for i := range d.Files {
		v := d.Files[i].view
		if v == nil {
			continue
		}
		v.highContrast = d.highContrast
		v.emphasizeGaps = d.emphasizeGaps
		v.signs = d.signs
		v.signsColor = d.signsColor
		v.gutterHighlight = d.gutterHighlight
		v.colorNumbers = d.colorNumbers
		v.gapChevron = d.chevronCollapsed
		v.minGutter = d.gutterW
		v.SetIndentGuides(d.indentGuides)
		v.SetHighlightFirstIndentGuide(!d.disableFirstIndentGuideHighlight)
		v.SetFullLineSelection(d.fullLineSelection)
		v.applyOverlayOptions()
	}
}
func (d *CommitDetailWidget) DiffCollapsedEmphasis() bool { return d.emphasizeGaps }

func (d *CommitDetailWidget) ContextMode() DiffContextMode { return d.contextMode }

func (d *CommitDetailWidget) SetContextMode(mode DiffContextMode) {
	d.contextExplicit = true
	if d.contextMode == mode {
		if mode == DiffContextFullFile {
			for i := range d.Files {
				d.requestFileContext(i, -1)
			}
		}
		return
	}
	d.applyContextMode(mode)
}

func (d *CommitDetailWidget) ApplyDefaultContextMode(mode DiffContextMode) {
	if d.contextExplicit {
		return
	}
	d.applyContextMode(mode)
}

func (d *CommitDetailWidget) applyContextMode(mode DiffContextMode) {
	if d.contextMode == mode {
		return
	}
	d.contextMode = mode
	if mode == DiffContextChangesOnly {
		for i := range d.Files {
			clear(d.Files[i].expandedGaps)
			d.Files[i].pendingGap = -1
		}
	}
	d.TopLine = 0
	d.LeftCol = 0
	d.ClearSelection()
	d.rebuildRows()
	if mode == DiffContextFullFile {
		for i := range d.Files {
			d.requestFileContext(i, -1)
		}
	}
}

func (d *CommitDetailWidget) requestFileContext(fileIndex, gap int) {
	if fileIndex < 0 || fileIndex >= len(d.Files) {
		return
	}
	file := &d.Files[fileIndex]
	if file.FullFileState == CommitDetailFullFileLoaded {
		if gap >= 0 {
			file.expandedGaps[gap] = true
			d.rebuildRows()
			d.ClearSelection()
		}
		return
	}
	if file.FullFileState == CommitDetailFullFileLoading || d.OnFetchContext == nil {
		return
	}
	if gap >= 0 {
		file.pendingGap = gap
	}
	file.FullFileState = CommitDetailFullFileLoading
	file.FullFileErr = ""
	d.rebuildRows()
	d.OnFetchContext(fileIndex, *file)
}

func (d *CommitDetailWidget) ApplyFileContext(fileIndex int, key string, oldLines, newLines []string, contextErr ...string) bool {
	errText := ""
	if len(contextErr) > 0 {
		errText = contextErr[0]
	} else if oldLines == nil && newLines == nil {
		errText = i18n.Text("changes.couldNotLoadFullFile")
	}
	return d.ApplyFileContextContent(fileIndex, key, oldLines, newLines, CommitDetailContentText, errText)
}

func (d *CommitDetailWidget) ApplyFileContextContent(fileIndex int, key string, oldLines, newLines []string, contentKind CommitDetailContentKind, errText string) bool {
	if fileIndex < 0 || fileIndex >= len(d.Files) || commitDetailFileKey(d.Files[fileIndex]) != key {
		return false
	}
	file := &d.Files[fileIndex]
	if errText == "" {
		file.oldLines = oldLines
		file.newLines = newLines
		file.ContentKind = contentKind
		file.FullFileState = CommitDetailFullFileLoaded
		file.FullFileErr = ""
	} else {
		file.FullFileState = CommitDetailFullFileFailed
		file.FullFileErr = errText
	}
	if file.FullFileState == CommitDetailFullFileLoaded && file.pendingGap >= 0 {
		file.expandedGaps[file.pendingGap] = true
	}
	file.pendingGap = -1
	d.rebuildRows()
	d.ClearSelection()
	return true
}

func CommitDetailContextKey(file CommitDetailFile) string { return commitDetailFileKey(file) }

func commitDetailFileKey(file CommitDetailFile) string {
	return file.OldPath + "\x00" + file.Path + "\x00" + string([]byte{byte(file.Boundary)}) + "\x00" + file.ConflictCode + "\x00" + strconv.Quote(file.Group) + "\x00" + fmt.Sprintf("%q", file.ConflictSources) + "\x00" + strconv.Quote(file.ConflictID)
}

func (d *CommitDetailWidget) IsWrapped() bool { return d.wrapMode == DiffWrapOn }

func (d *CommitDetailWidget) SetWrapped(wrapped bool) {
	mode := DiffWrapOff
	if wrapped {
		mode = DiffWrapOn
	}
	d.SetWrapMode(mode)
}

func (d *CommitDetailWidget) WrapMode() DiffWrapMode { return d.wrapMode }

func (d *CommitDetailWidget) SetWrapMode(mode DiffWrapMode) {
	d.wrapExplicit = true
	d.applyWrapMode(mode)
}

func (d *CommitDetailWidget) ApplyDefaultWrapMode(mode DiffWrapMode) {
	if d.wrapExplicit {
		return
	}
	d.applyWrapMode(mode)
}

func (d *CommitDetailWidget) applyWrapMode(mode DiffWrapMode) {
	if mode == d.wrapMode {
		return
	}
	d.wrapMode = mode
	d.TopLine = 0
	d.LeftCol = 0
	d.ClearSelection()
	d.rebuildRows()
}

func (d *CommitDetailWidget) Mode() DiffMode { return d.mode }

func (d *CommitDetailWidget) SetMode(mode DiffMode) {
	d.modeExplicit = true
	d.applyMode(mode)
}

func (d *CommitDetailWidget) ApplyDefaultMode(mode DiffMode) {
	if d.modeExplicit {
		return
	}
	d.applyMode(mode)
}

func (d *CommitDetailWidget) applyMode(mode DiffMode) {
	if mode == d.mode {
		return
	}
	d.CancelPointerCapture()
	d.mode = mode
	d.TopLine = 0
	d.LeftCol = 0
	d.ClearSelection()
	d.rebuildRows()
	if d.contextMode == DiffContextFullFile {
		for i := range d.Files {
			d.requestFileContext(i, -1)
		}
	}
}

func (d *CommitDetailWidget) SetDetail(message string, files []CommitDetailFile, errText string) {
	d.Loading = false
	d.Error = errText
	d.Message = message
	d.cancelFileDrag()
	d.Files = files
	d.collapsedFiles = make([]bool, len(files))
	for i := range d.Files {
		d.Files[i].expandedGaps = make(map[int]bool)
		d.Files[i].pendingGap = -1
	}
	d.TopLine = 0
	d.LeftCol = 0
	d.ClearSelection()
	d.rebuildRows()
	if d.contextMode == DiffContextFullFile {
		for i := range d.Files {
			d.requestFileContext(i, -1)
		}
	}
}

func (d *CommitDetailWidget) SetCurrentChanges(message string, files []CommitDetailFile, errText string) {
	if !d.CurrentChanges {
		return
	}
	d.Loading = false
	if errText != "" {
		if d.hasDetail {
			d.Error = ""
			d.RefreshError = errText
			d.rebuildRows()
			return
		}
		d.Error = errText
		d.RefreshError = ""
		return
	}

	type preservedFileState struct {
		collapsed    bool
		expandedGaps map[int]bool
		view         *DiffEditorWidget
	}
	preservedSelection, hasPreservedSelection := d.captureCurrentChangesSelection()
	preserved := make(map[string]preservedFileState, len(d.Files))
	for i, file := range d.Files {
		state := preservedFileState{expandedGaps: make(map[int]bool), view: file.view}
		if i < len(d.collapsedFiles) {
			state.collapsed = d.collapsedFiles[i]
		}
		maps.Copy(state.expandedGaps, file.expandedGaps)
		preserved[commitDetailFileKey(file)] = state
	}
	topLine := d.TopLine
	d.Error = ""
	d.RefreshError = ""
	d.Message = message
	d.cancelFileDrag()
	d.Files = files
	d.collapsedFiles = make([]bool, len(files))
	for i := range d.Files {
		d.Files[i].pendingGap = -1
		state, ok := preserved[commitDetailFileKey(d.Files[i])]
		if ok {
			d.collapsedFiles[i] = state.collapsed
			d.Files[i].expandedGaps = state.expandedGaps
			d.Files[i].view = state.view
		} else {
			d.Files[i].expandedGaps = make(map[int]bool)
		}
	}
	d.hasDetail = true
	d.TopLine = topLine
	d.rebuildRows()
	if !hasPreservedSelection || !d.restoreCurrentChangesSelection(preservedSelection) {
		d.ClearSelection()
	}
	d.clampScroll()
}

func (d *CommitDetailWidget) captureCurrentChangesSelection() (commitDetailPreservedSelection, bool) {
	for _, file := range d.Files {
		if file.view == nil {
			continue
		}
		if mark, ok := file.view.captureSelection(); ok {
			return commitDetailPreservedSelection{key: commitDetailFileKey(file), mark: mark}, true
		}
	}
	return commitDetailPreservedSelection{}, false
}

func (d *CommitDetailWidget) restoreCurrentChangesSelection(selection commitDetailPreservedSelection) bool {
	for _, file := range d.Files {
		if file.view != nil && commitDetailFileKey(file) == selection.key {
			return file.view.restoreSelection(selection.mark)
		}
	}
	return false
}

func (d *CommitDetailWidget) allFilesCollapsed() bool {
	if len(d.Files) == 0 {
		return false
	}
	for fileIndex := range d.Files {
		if fileIndex >= len(d.collapsedFiles) || !d.collapsedFiles[fileIndex] {
			return false
		}
	}
	return true
}

func (d *CommitDetailWidget) CollapseAllFiles() {
	d.setAllFilesCollapsed(true)
}

func (d *CommitDetailWidget) ExpandAllFiles() {
	d.setAllFilesCollapsed(false)
}

func (d *CommitDetailWidget) setAllFilesCollapsed(collapsed bool) {
	if len(d.collapsedFiles) != len(d.Files) {
		d.collapsedFiles = make([]bool, len(d.Files))
	}
	for fileIndex := range d.collapsedFiles {
		d.collapsedFiles[fileIndex] = collapsed
	}
	d.afterCollapseChange()
}

func (d *CommitDetailWidget) toggleFile(fileIndex int) {
	if fileIndex < 0 || fileIndex >= len(d.Files) {
		return
	}
	if len(d.collapsedFiles) != len(d.Files) {
		d.collapsedFiles = make([]bool, len(d.Files))
	}
	d.collapsedFiles[fileIndex] = !d.collapsedFiles[fileIndex]
	d.afterCollapseChange()
}

func (d *CommitDetailWidget) afterCollapseChange() {
	d.ClearSelection()
	d.rebuildRows()
	d.clampScroll()
}

func (d *CommitDetailWidget) cancelFileDrag() {
	if d.capturedFile >= 0 && d.capturedFile < len(d.Files) {
		if v := d.Files[d.capturedFile].view; v != nil {
			v.cancelPointer()
		}
	}
	d.capturedFile = -1
	d.primaryPressed = false
	d.divider.dragging = false
	for i := range d.Files {
		if v := d.Files[i].view; v != nil {
			v.divider.dragging = false
		}
	}
}

func (d *CommitDetailWidget) rebuildRows() {
	selection, keep := d.captureCurrentChangesSelection()
	d.buildRows()
	if keep {
		d.restoreCurrentChangesSelection(selection)
	}
}

func (d *CommitDetailWidget) buildRows() {
	d.navValid = false
	d.rows = nil
	d.visualRows = nil
	d.visualRowsW = -1
	d.maxLineW = 0
	d.gutterW = 4
	if d.Error != "" {
		return
	}

	header := d.Header
	if header == "" {
		header = i18n.Text("changes.commitMessage")
	}
	d.rows = append(d.rows, commitDetailRow{kind: commitDetailMessageHeaderRow, text: header, bold: true})
	if d.Metadata != "" {
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailMetadataRow, text: d.Metadata})
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailSpacerRow})
	}
	if summary := d.summaryText(); summary != "" {
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailSummaryRow, text: summary})
		d.recordWidth(summary)
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailSpacerRow})
	}
	d.rows = append(d.rows, d.buildMessageRows()...)
	if d.RefreshError != "" {
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: d.RefreshError, danger: true})
		d.recordWidth(d.RefreshError)
	}
	d.rows = append(d.rows, commitDetailRow{kind: commitDetailHeaderDividerRow})
	d.rows = append(d.rows, commitDetailRow{kind: commitDetailSpacerRow})

	maxLine := 0
	for fileIndex := range d.Files {
		file := &d.Files[fileIndex]
		if fileIndex > 0 {
			d.rows = append(d.rows, commitDetailRow{kind: commitDetailSpacerRow})
		}
		heading := commitDetailFileHeading(*file)
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailHeadingRow, text: heading, bold: true, fileIndex: fileIndex})
		if fileIndex < len(d.collapsedFiles) && d.collapsedFiles[fileIndex] {
			continue
		}
		if d.contextMode == DiffContextFullFile {
			var notice string
			var danger bool
			switch file.FullFileState {
			case CommitDetailFullFileIdle:
				notice = i18n.Text("changes.fullFileNotLoaded")
			case CommitDetailFullFileLoading:
				notice = i18n.Text("changes.loadingFullFile")
			case CommitDetailFullFileFailed:
				notice = file.FullFileErr
				if notice == "" {
					notice = i18n.Text("changes.couldNotLoadFullFile")
				}
				danger = true
			}
			if notice != "" {
				d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: notice, danger: danger, fileIndex: fileIndex})
				d.recordWidth(notice)
			}
		}

		switch {
		case file.Error != "":
			d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: file.Error, fileIndex: fileIndex})
			d.recordWidth(file.Error)
		case file.ContentKind == CommitDetailContentBinary:
			binary := i18n.Text("changes.binaryFileChanged")
			d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: binary, fileIndex: fileIndex})
			d.recordWidth(binary)
		case file.ContentKind == CommitDetailContentEmpty:
			empty := i18n.Text("changes.emptyFileChanged")
			switch file.Status {
			case "A", "?":
				empty = i18n.Text("changes.emptyFileAdded")
			case "D":
				empty = i18n.Text("changes.emptyFileDeleted")
			}
			d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: empty, fileIndex: fileIndex})
			d.recordWidth(empty)
		default:
			v := d.fileView(file)
			if len(v.Lines) == 0 {
				noChanges := i18n.Text("changes.noLineChanges")
				d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: noChanges, fileIndex: fileIndex})
				d.recordWidth(noChanges)
				continue
			}
			d.rows = append(d.rows, commitDetailRow{kind: commitDetailDiffRow, fileIndex: fileIndex})
			d.maxLineW = max(d.maxLineW, v.maxTextWidth())
			maxLine = max(maxLine, v.maxLineNumber())
		}
	}
	if len(d.Files) == 0 && !d.CurrentChanges {
		noFiles := i18n.Text("general.noFiles")
		d.rows = append(d.rows, commitDetailRow{kind: commitDetailNoticeRow, text: noFiles})
		d.recordWidth(noFiles)
	}
	if maxLine > 0 {
		d.gutterW = textwidth.String(strconv.Itoa(maxLine)) + 3
	}
	d.applyViewOptions()
}

// fileView projects a file's diff into its diff widget, creating the widget
// on first use. The widget keeps its own panes across rebuilds so a refresh
// can restore a selection inside it.
func (d *CommitDetailWidget) fileView(file *CommitDetailFile) *DiffEditorWidget {
	v := file.view
	if v == nil {
		v = NewDiffEditorWidget(file.Path, diff.FileDiff{}, nil, nil, false)
		v.setEmbedded()
		file.view = v
	}
	v.SetSyntaxHighlight(d.SyntaxHighlight && file.Path != "")
	v.SetIndentGuides(d.indentGuides)
	v.SetHighlightFirstIndentGuide(!d.disableFirstIndentGuideHighlight)
	v.SetFullLineSelection(d.fullLineSelection)
	v.divider.fraction = d.divider.fraction
	v.mode = d.mode
	v.wrapMode = d.wrapMode
	v.focusLeft = false
	if d.gutterStyle != "" {
		v.setGutterStyle(d.gutterStyle)
	}
	loaded := file.FullFileState == CommitDetailFullFileLoaded
	v.setSource(file.Diff, file.oldLines, file.newLines, loaded, d.contextMode == DiffContextFullFile, file.expandedGaps)
	return v
}

func (d *CommitDetailWidget) recordWidth(text string) {
	if width := diffLineVisualWidth(text); width > d.maxLineW {
		d.maxLineW = width
	}
}

func commitDetailFileHeading(file CommitDetailFile) string {
	path := displayCommitDetailPath(file.Path)
	if file.OldPath != "" && file.OldPath != file.Path {
		path = fmt.Sprintf("%s → %s", displayCommitDetailPath(file.OldPath), path)
	}
	if file.Stage == CommitDetailStageNone {
		return path
	}
	if file.Stage == CommitDetailStageConflict {
		return i18n.Format("changes.conflict", i18n.Args{"status": StatusBadge(file.Status), "path": path, "conflictCode": file.ConflictCode})
	}
	stage := i18n.Text("changes.unstagedState")
	switch file.Stage {
	case CommitDetailStageStaged:
		stage = i18n.Text("changes.stagedState")
	case CommitDetailStageMixed:
		stage = i18n.Text("changes.mixed")
	case CommitDetailStageWorkingCopy:
		stage = i18n.Text("changes.workingCopyState")
	}
	return fmt.Sprintf("%s  %s · %s", StatusBadge(file.Status), path, stage)
}

func displayCommitDetailPath(path string) string {
	for _, r := range path {
		if !unicode.IsGraphic(r) {
			return strconv.QuoteToGraphic(path)
		}
	}
	return path
}

func (d *CommitDetailWidget) Render(surface Surface) {
	w, h := surface.Size()
	r := d.GetRect()
	if w <= 0 || h <= 0 {
		return
	}
	surface.Fill(term.Cell{Ch: ' ', Style: term.StyleDefault})

	if d.Loading {
		loadingText := d.LoadingText
		if loadingText == "" {
			loadingText = i18n.Format("changes.loadingCommit", i18n.Args{"short": d.Short})
		}
		surface.DrawText(0, 0, loadingText, w, term.StyleMuted)
		return
	}
	if d.Error != "" {
		surface.DrawText(0, 0, d.Error, w, term.StyleDanger)
		return
	}

	viewW, viewH, showV, showH := d.layout(w, h)
	layoutDiffDivider(&d.divider, r.X, viewW)
	d.viewH = viewH
	leftStart, leftW, rightStart, rightW := d.sideGeometry(viewW)
	d.layoutViewW = viewW
	d.layoutLeftStart = leftStart
	d.layoutLeftW = leftW
	d.layoutRightStart = rightStart
	d.layoutRightW = rightW
	d.fileControls = nil
	d.topControl = Rect{}
	d.stickyRect = Rect{}
	d.stickyControl = commitDetailControl{fileIndex: -1}
	d.clampScroll()
	if d.keyboardDisclosure {
		d.reconcileDisclosure(d.disclosureRows())
	}

	leftCol := d.LeftCol
	if d.IsWrapped() {
		leftCol = 0
	}
	for screenY := 0; screenY < viewH; {
		visualIndex := d.TopLine + screenY
		if visualIndex >= len(d.visualRows) {
			break
		}
		visual := d.visualRows[visualIndex]
		row := d.rows[visual.row]
		if row.kind != commitDetailDiffRow {
			d.renderRow(surface, visual.row, row, visual, screenY, viewW)
			screenY++
			continue
		}
		n := 1
		for screenY+n < viewH && visualIndex+n < len(d.visualRows) && d.visualRows[visualIndex+n].row == visual.row {
			n++
		}
		if v := d.rowView(visual.row); v != nil {
			if d.configurePaneLinks != nil {
				path := d.Files[row.fileIndex].Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(d.Dir, path)
				}
				for _, pane := range v.viewPanes() {
					d.configurePaneLinks(pane, path)
				}
			}
			rect := Rect{X: r.X, Y: r.Y + screenY, W: viewW, H: n}
			v.focusedGap = nil
			if d.selectedDisclosure.gap >= 0 && d.disclosureFocused(row.fileIndex, d.selectedDisclosure.gap) {
				v.focusedGap = &d.selectedDisclosure.gap
			}
			v.applyOverlayOptions()
			v.divider.dragging = d.divider.dragging
			v.renderEmbedded(surface.Sub(Rect{X: 0, Y: screenY, W: viewW, H: n}), rect, visual.offset, leftCol)
		}
		screenY += n
	}
	d.renderStickyHeading(surface, viewW)

	if showV {
		d.scrollbar.X = r.X + viewW
		d.scrollbar.Y = r.Y
		d.scrollbar.Height = viewH
		d.scrollbar.TotalItems = d.totalVisualRows
		d.scrollbar.TopItem = d.TopLine
		d.scrollbar.Render(surface, viewW, 0)
	} else {
		d.scrollbar.TotalItems = 0
	}
	if showH && viewH < h {
		d.renderHorizontalScrollbars(surface, r, viewW, viewH)
	} else {
		d.hscrollbar.TotalCols = 0
		d.rhscroll.TotalCols = 0
	}
}

func (d *CommitDetailWidget) rowView(rowIndex int) *DiffEditorWidget {
	if rowIndex < 0 || rowIndex >= len(d.rows) {
		return nil
	}
	row := d.rows[rowIndex]
	if row.kind != commitDetailDiffRow || row.fileIndex < 0 || row.fileIndex >= len(d.Files) {
		return nil
	}
	return d.Files[row.fileIndex].view
}

func (d *CommitDetailWidget) layout(w, h int) (viewW, viewH int, showV, showH bool) {
	viewH = h
	// Visual rows are cached for one width; starting from the last frame's
	// scrollbar keeps a steady frame from rebuilding them at both widths.
	showV = d.totalVisualRows > viewH
	for range 3 {
		viewW = max(w, 0)
		if showV {
			viewW--
		}
		if d.visualRowsW != viewW {
			d.visualRows = d.buildVisualRows(viewW)
			d.visualRowsW = viewW
		}
		d.totalVisualRows = len(d.visualRows)
		d.maxLeftCol = d.horizontalLimit(viewW)
		showH = d.maxLeftCol > 0
		newViewH := h
		if showH {
			newViewH--
		}
		newShowV := d.totalVisualRows > newViewH
		if newViewH == viewH && newShowV == showV {
			break
		}
		viewH = newViewH
		showV = newShowV
	}
	if viewW < 0 {
		viewW = 0
	}
	if viewH < 0 {
		viewH = 0
	}
	return
}

func (d *CommitDetailWidget) buildVisualRows(viewW int) []commitDetailVisualRow {
	if viewW <= 0 {
		return nil
	}
	wrap := d.IsWrapped()
	visualRows := make([]commitDetailVisualRow, 0, len(d.rows))
	for rowIndex, row := range d.rows {
		if row.kind == commitDetailMessageRow {
			visualRows = append(visualRows, d.messageVisualRows(rowIndex, row, viewW)...)
			continue
		}
		if row.kind == commitDetailDiffRow {
			v := d.rowView(rowIndex)
			if v == nil {
				continue
			}
			for offset := range v.embedRows(viewW) {
				visualRows = append(visualRows, commitDetailVisualRow{row: rowIndex, offset: offset})
			}
			continue
		}
		starts := []int{0}
		if wrap {
			switch row.kind {
			case commitDetailMessageHeaderRow, commitDetailHeaderDividerRow, commitDetailSpacerRow:
			case commitDetailHeadingRow:
				starts = diffWrapStarts(row.text, viewW-3-fileIconPrefixWidth(d.Icons, d.Files[row.fileIndex].Path))
			case commitDetailMetadataRow:
				starts = diffWrapStarts(row.text, viewW-2)
			default:
				starts = diffWrapStarts(row.text, viewW)
			}
		}
		for segment, start := range starts {
			visualRows = append(visualRows, commitDetailVisualRow{row: rowIndex, leftStart: start, continuation: segment > 0})
		}
	}
	return visualRows
}

// sideGeometry returns the content widths used for every diff row. The parent
// owns these layout values; row renderers and scrollbar placement reuse them.
func (d *CommitDetailWidget) sideGeometry(viewW int) (leftStart, leftW, rightStart, rightW int) {
	if d.mode == DiffModeUnified {
		return d.gutterW, viewW - d.gutterW, 0, 0
	}
	dividerX := diffSplitWidth(viewW, d.divider.fraction)
	leftStart = d.gutterW
	leftW = dividerX - d.gutterW
	rightStart = dividerX + 1 + d.gutterW
	rightW = viewW - rightStart
	return
}

func (d *CommitDetailWidget) renderRow(surface Surface, rowIndex int, row commitDetailRow, visual commitDetailVisualRow, y, viewW int) {
	switch row.kind {
	case commitDetailMessageHeaderRow:
		d.renderMessageHeader(surface, y, viewW)
	case commitDetailHeaderDividerRow:
		d.renderHeaderDivider(surface, y, viewW)
	case commitDetailMetadataRow:
		blank := term.Cell{Ch: ' ', Style: term.StyleDefault, BgStyle: term.StyleCommitHeader}
		drawTextSegment(surface, 1, y, viewW-2, row.text, visual.leftStart, 0, blank, func(_ int, ch rune) term.Cell {
			return term.Cell{Ch: ch, Style: term.StyleMuted, BgStyle: term.StyleCommitHeader}
		})
	case commitDetailSummaryRow:
		d.renderSummary(surface, y, viewW)
	case commitDetailSpacerRow:
		return
	case commitDetailMessageRow:
		d.renderMarkdownRow(surface, rowIndex, row, visual, y, viewW)
	case commitDetailHeadingRow:
		d.renderHeading(surface, rowIndex, row, visual, y, viewW)
	case commitDetailNoticeRow:
		style := term.StyleMuted
		if row.danger || row.fileIndex >= 0 && row.fileIndex < len(d.Files) && d.Files[row.fileIndex].Error != "" {
			style = term.StyleDanger
		}
		d.drawTextRow(surface, 0, y, viewW, row.text, style, term.StyleDefault, false, visual.leftStart, rowIndex, true)
	}
}

func (d *CommitDetailWidget) renderMessageHeader(surface Surface, y, viewW int) {
	for column := range viewW {
		surface.SetCell(column, y, term.Cell{Ch: ' ', Style: term.StyleCommitHeader})
	}
	header := d.Header
	if header == "" {
		header = i18n.Text("changes.commitMessage")
	}
	d.drawStaticText(surface, 1, y, viewW-2, header, term.StyleCommitHeader, term.StyleCommitHeader, true)
	if len(d.Files) == 0 {
		return
	}
	label := i18n.Text("changes.collapseAll")
	if d.allFilesCollapsed() {
		label = i18n.Text("changes.expandAll")
	}
	controlW := textwidth.String(label)
	controlX := viewW - controlW - 1
	if controlX < 1 || controlX <= 1+textwidth.String(header) && !(d.keyboardDisclosure && d.selectedDisclosure.file == "") {
		return
	}
	controlStyle := term.StyleCommitHeader
	if d.disclosureFocused(-1, -1) {
		controlStyle = term.StyleSidebarSelected
	}
	d.drawStaticText(surface, controlX, y, controlW, label, controlStyle, controlStyle, true)
	r := d.GetRect()
	d.topControl = Rect{X: r.X + controlX, Y: r.Y + y, W: controlW, H: 1}
}

func (d *CommitDetailWidget) renderHeaderDivider(surface Surface, y, viewW int) {
	for column := range viewW {
		surface.SetCell(column, y, term.Cell{Ch: '─', Style: term.StyleBorder})
	}
}

func (d *CommitDetailWidget) renderHeading(surface Surface, rowIndex int, row commitDetailRow, visual commitDetailVisualRow, y, viewW int) {
	bg := term.StyleDefault
	if d.disclosureFocused(row.fileIndex, -1) {
		bg = term.StyleSidebarSelected
		surface.ClearRect(0, y, viewW, 1, bg)
	}
	headingStyle := term.StyleDefault
	if row.fileIndex >= 0 && row.fileIndex < len(d.Files) && d.Files[row.fileIndex].Stage != CommitDetailStageNone {
		headingStyle = StatusStyle(d.Files[row.fileIndex].Status)
	}
	if bg == term.StyleSidebarSelected {
		headingStyle = bg
	}
	collapsed := row.fileIndex >= 0 && row.fileIndex < len(d.collapsedFiles) && d.collapsedFiles[row.fileIndex]
	if !visual.continuation {
		surface.SetCell(1, y, term.Cell{Ch: d.chevron(collapsed), Style: headingStyle, BgStyle: bg, Bold: true})
	}
	r := d.GetRect()
	d.fileControls = append(d.fileControls, commitDetailControl{
		rect:      Rect{X: r.X, Y: r.Y + y, W: viewW, H: 1},
		fileIndex: row.fileIndex,
	})
	textX := 3
	if row.fileIndex >= 0 && row.fileIndex < len(d.Files) {
		path := d.Files[row.fileIndex].Path
		if visual.continuation {
			textX += fileIconPrefixWidth(d.Icons, path)
		} else {
			textX = drawFileIcon(surface, textX, y, viewW, fileIconRender{
				mode: d.Icons, path: path, bgStyle: bg, selected: bg == term.StyleSidebarSelected, bold: true,
			})
		}
	}
	d.drawTextRow(surface, textX, y, viewW-textX, row.text, headingStyle, bg, row.bold, visual.leftStart, rowIndex, false)
	if !visual.continuation && row.fileIndex >= 0 && row.fileIndex < len(d.Files) {
		d.renderFileStats(surface, &d.Files[row.fileIndex], textX, y, viewW, row.text, bg)
	}
}

func (d *CommitDetailWidget) drawStaticText(surface Surface, x, y, width int, text string, style, bg term.Style, bold bool) {
	blank := term.Cell{Ch: ' ', Style: style, BgStyle: bg}
	drawTextSegment(surface, x, y, width, text, 0, 0, blank, func(_ int, ch rune) term.Cell {
		return term.Cell{Ch: ch, Style: style, BgStyle: bg, Bold: bold}
	})
}

func (d *CommitDetailWidget) drawTextRow(surface Surface, x, y, width int, text string, style, bg term.Style, bold bool, segmentStart, rowIndex int, scroll bool) {
	leftScroll := 0
	if scroll && !d.IsWrapped() {
		leftScroll = d.LeftCol
	}
	blank := term.Cell{Ch: ' ', Style: term.StyleDefault, BgStyle: bg}
	drawTextSegment(surface, x, y, width, text, segmentStart, leftScroll, blank, func(runeIndex int, ch rune) term.Cell {
		cell := term.Cell{Ch: ch, Style: style, BgStyle: bg, Bold: bold}
		if rowIndex >= 0 && d.hasSelection && d.selection.Contains(rowIndex, runeIndex) {
			cell.BgStyle = term.StyleSelection
		}
		return cell
	})
}

func (d *CommitDetailWidget) rowText(rowIndex int) (string, bool) {
	if rowIndex < 0 || rowIndex >= len(d.rows) {
		return "", false
	}
	row := d.rows[rowIndex]
	if row.kind == commitDetailMessageRow && row.markdown.Kind == markdown.KindDivider {
		return "", false
	}
	switch row.kind {
	case commitDetailMessageRow, commitDetailHeadingRow, commitDetailNoticeRow:
		return row.text, true
	default:
		return "", false
	}
}

func (d *CommitDetailWidget) visualAt(my int) (commitDetailVisualRow, bool) {
	localY := my - d.GetRect().Y
	if localY < 0 || localY >= d.viewH {
		return commitDetailVisualRow{}, false
	}
	visualIndex := d.TopLine + localY
	if visualIndex < 0 || visualIndex >= len(d.visualRows) {
		return commitDetailVisualRow{}, false
	}
	return d.visualRows[visualIndex], true
}

// fileAt reports the file whose diff is drawn under the pointer.
func (d *CommitDetailWidget) fileAt(mx, my int) (int, bool) {
	if pointInCommitDetailRect(mx, my, d.stickyRect) {
		return 0, false
	}
	localX := mx - d.GetRect().X
	if localX < 0 || localX >= d.layoutViewW {
		return 0, false
	}
	visual, ok := d.visualAt(my)
	if !ok || d.rows[visual.row].kind != commitDetailDiffRow || d.rowView(visual.row) == nil {
		return 0, false
	}
	return d.rows[visual.row].fileIndex, true
}

func (d *CommitDetailWidget) screenToSelection(mx, my int) (pos diffSelPos, ok bool) {
	if pointInCommitDetailRect(mx, my, d.stickyRect) {
		return diffSelPos{}, false
	}
	localX := mx - d.GetRect().X
	if localX < 0 || localX >= d.layoutViewW {
		return diffSelPos{}, false
	}
	visual, ok := d.visualAt(my)
	if !ok {
		return diffSelPos{}, false
	}
	rowIndex := visual.row
	textX, textW := 0, d.layoutViewW
	switch d.rows[rowIndex].kind {
	case commitDetailMessageRow:
		textX, textW = 1, d.layoutViewW-2
	case commitDetailNoticeRow:
	case commitDetailHeadingRow:
		textX, textW = 3, d.layoutViewW-3
	default:
		return diffSelPos{}, false
	}
	if textW <= 0 || localX < textX || localX >= textX+textW {
		return diffSelPos{}, false
	}
	text, selectable := d.rowText(rowIndex)
	if !selectable {
		return diffSelPos{}, false
	}
	visualCol := localX - textX
	if d.rows[rowIndex].kind == commitDetailMessageRow {
		row := d.rows[rowIndex]
		if !row.markdown.Kind.Wrappable() {
			visualCol += d.LeftCol
		}
		col := diffSegmentVisualColToRune(text, visual.leftStart, max(0, visualCol-visual.prefixWidth()))
		return diffSelPos{Line: rowIndex, Col: min(col, visual.messageEnd)}, true
	}
	if !d.IsWrapped() && d.rows[rowIndex].kind != commitDetailHeadingRow {
		visualCol += d.LeftCol
	}
	return diffSelPos{Line: rowIndex, Col: diffSegmentVisualColToRune(text, visual.leftStart, visualCol)}, true
}

func (d *CommitDetailWidget) selectionText() string {
	if !d.hasSelection {
		return ""
	}
	return d.selection.Text(len(d.rows), d.rowText)
}

// SelectedText returns the active selection text, or an empty string if no selection is active.
func (d *CommitDetailWidget) SelectedText() string {
	if text := d.selectionText(); text != "" {
		return text
	}
	for i := range d.Files {
		if v := d.Files[i].view; v != nil && v.hasSelection() {
			return v.SelectedText()
		}
	}
	return ""
}

func (d *CommitDetailWidget) CopySelection() string {
	if text := d.selectionText(); text != "" {
		d.ClearSelection()
		return text
	}
	for i := range d.Files {
		if v := d.Files[i].view; v != nil && v.hasSelection() {
			return v.CopySelection()
		}
	}
	return ""
}

func (d *CommitDetailWidget) ClearSelection() {
	d.hasSelection = false
	d.selecting = false
	d.clearFileSelections(-1)
}

func (d *CommitDetailWidget) clearFileSelections(except int) {
	for i := range d.Files {
		if v := d.Files[i].view; v != nil && i != except {
			v.ClearSelection()
		}
	}
}

func (d *CommitDetailWidget) selectWordAt(rowIndex, col int) bool {
	text, ok := d.rowText(rowIndex)
	if !ok {
		return false
	}
	return d.selection.SelectWord(rowIndex, col, text)
}

func (d *CommitDetailWidget) renderStickyHeading(surface Surface, viewW int) {
	if viewW <= 0 || d.TopLine <= 0 {
		return
	}
	if d.TopLine >= len(d.visualRows) {
		return
	}
	row := d.rows[d.visualRows[d.TopLine].row]
	if row.kind != commitDetailDiffRow && row.kind != commitDetailNoticeRow {
		return
	}
	if row.fileIndex < 0 || row.fileIndex >= len(d.Files) {
		return
	}
	bg := term.StyleDefault
	if d.disclosureFocused(row.fileIndex, -1) {
		bg = term.StyleSidebarSelected
	}
	surface.ClearRect(0, 0, viewW, 1, bg)
	headingStyle := term.StyleDefault
	if d.Files[row.fileIndex].Stage != CommitDetailStageNone {
		headingStyle = StatusStyle(d.Files[row.fileIndex].Status)
	}
	if bg == term.StyleSidebarSelected {
		headingStyle = bg
	}
	surface.SetCell(1, 0, term.Cell{Ch: d.chevron(false), Style: headingStyle, BgStyle: bg, Bold: true})
	textX := drawFileIcon(surface, 3, 0, viewW, fileIconRender{
		mode: d.Icons, path: d.Files[row.fileIndex].Path, bgStyle: bg, selected: bg == term.StyleSidebarSelected, bold: true,
	})
	path := truncateCommitDetailPath(commitDetailFileHeading(d.Files[row.fileIndex]), viewW-textX)
	drawTextSegment(surface, textX, 0, viewW-textX, path, 0, 0, term.Cell{Ch: ' ', BgStyle: bg}, func(_ int, ch rune) term.Cell {
		return term.Cell{Ch: ch, Style: headingStyle, BgStyle: bg, Bold: true}
	})
	r := d.GetRect()
	d.stickyRect = Rect{X: r.X, Y: r.Y, W: viewW, H: 1}
	d.stickyControl = commitDetailControl{
		rect:      d.stickyRect,
		fileIndex: row.fileIndex,
	}
}

func truncateCommitDetailPath(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if textwidth.String(text) <= width {
		return text
	}
	runes := []rune(text)
	tailWidth := 0
	start := len(runes)
	for start > 0 {
		runeWidth := textwidth.Rune(runes[start-1])
		if tailWidth+runeWidth > width-1 {
			break
		}
		tailWidth += runeWidth
		start--
	}
	return "…" + string(runes[start:])
}

func (d *CommitDetailWidget) renderHorizontalScrollbars(surface Surface, r Rect, viewW, y int) {
	leftStart, leftW, rightStart, rightW := d.sideGeometry(viewW)
	if leftW <= 0 || d.mode == DiffModeSplit && rightW <= 0 {
		d.hscrollbar.X, d.hscrollbar.Y = r.X, r.Y+y
		d.hscrollbar.Width = viewW
		d.hscrollbar.TotalCols = viewW + d.maxLeftCol
		d.hscrollbar.LeftCol = d.LeftCol
		d.hscrollbar.Render(surface, 0, y)
		d.rhscroll.TotalCols = 0
		return
	}
	d.hscrollbar.X = r.X + leftStart
	d.hscrollbar.Y = r.Y + y
	d.hscrollbar.Width = leftW
	d.hscrollbar.TotalCols = leftW + d.maxLeftCol
	d.hscrollbar.LeftCol = d.LeftCol
	d.hscrollbar.Render(surface, leftStart, y)
	for column := 0; column < d.gutterW; column++ {
		surface.SetCell(column, y, term.Cell{Ch: ' '})
	}
	if d.mode == DiffModeUnified {
		d.rhscroll.TotalCols = 0
		return
	}

	dividerX := diffSplitWidth(viewW, d.divider.fraction)
	d.rhscroll.X = r.X + rightStart
	d.rhscroll.Y = r.Y + y
	d.rhscroll.Width = rightW
	d.rhscroll.TotalCols = rightW + d.maxLeftCol
	d.rhscroll.LeftCol = d.LeftCol
	d.rhscroll.Render(surface, rightStart, y)

	surface.SetCell(dividerX, y, term.Cell{Ch: '│', Style: term.StyleBorder})
	for column := dividerX + 1; column < rightStart; column++ {
		surface.SetCell(column, y, term.Cell{Ch: ' '})
	}
}

func (d *CommitDetailWidget) clampScroll() {
	maxTop := max(d.totalVisualRows-d.viewH, 0)
	if d.TopLine < 0 {
		d.TopLine = 0
	}
	if d.TopLine > maxTop {
		d.TopLine = maxTop
	}
	if d.LeftCol < 0 {
		d.LeftCol = 0
	}
	if d.LeftCol > d.maxLeftCol {
		d.LeftCol = d.maxLeftCol
	}
}

func (d *CommitDetailWidget) OwnsPointerCapture() bool {
	return d.divider.dragging || d.selecting || d.capturedFile >= 0 || d.scrollbar.IsDragging() || d.hscrollbar.IsDragging() || d.rhscroll.IsDragging()
}

// wheelButtons is the full set of wheel report bits; anything else in a wheel
// report is a held button and belongs on the drag path.
const wheelButtons = tcell.WheelUp | tcell.WheelDown | tcell.WheelLeft | tcell.WheelRight

func (d *CommitDetailWidget) HandleEvent(ev tcell.Event) EventResult {
	if event, ok := ev.(*tcell.EventMouse); ok {
		if result := d.handleDividerMouse(event); result != EventIgnored {
			return result
		}
		// A scrollbar drag swallows wheel reports and hands back its cached
		// offset, so wheel-only reports scroll here before the scrollbars.
		if buttons := event.Buttons(); buttons&wheelButtons != 0 && buttons&^wheelButtons == 0 {
			return d.handleWheel(event)
		}
	}
	if newTop, result := d.scrollbar.HandleEvent(ev); result != EventIgnored {
		d.navValid = false
		d.TopLine = newTop
		d.refreshGapHover(ev)
		if d.scrollbar.IsDragging() {
			return EventCaptured
		}
		return EventConsumed
	}
	if d.maxLeftCol > 0 {
		if newLeft, result := d.hscrollbar.HandleEvent(ev); result != EventIgnored {
			d.LeftCol = newLeft
			d.refreshGapHover(ev)
			if d.hscrollbar.IsDragging() {
				return EventCaptured
			}
			return EventConsumed
		}
		if newLeft, result := d.rhscroll.HandleEvent(ev); result != EventIgnored {
			d.LeftCol = newLeft
			d.refreshGapHover(ev)
			if d.rhscroll.IsDragging() {
				return EventCaptured
			}
			return EventConsumed
		}
	}

	switch event := ev.(type) {
	case *tcell.EventKey:
		if d.handleDisclosureKey(event) {
			return EventConsumed
		}
		switch event.Key() {
		case tcell.KeyUp:
			d.TopLine--
		case tcell.KeyDown:
			d.TopLine++
		case tcell.KeyLeft:
			d.LeftCol--
		case tcell.KeyRight:
			d.LeftCol++
		case tcell.KeyPgUp:
			d.TopLine -= d.viewH
		case tcell.KeyPgDn:
			d.TopLine += d.viewH
		case tcell.KeyHome:
			d.TopLine = 0
			d.LeftCol = 0
		case tcell.KeyEnd:
			d.TopLine = d.totalVisualRows - d.viewH
		default:
			return EventIgnored
		}
		d.navValid = false
		d.clampScroll()
		return EventConsumed
	case *tcell.EventMouse:
		if result := d.handleWheel(event); result != EventIgnored {
			return result
		}
		buttons := event.Buttons()
		sideways := widgets.HorizontalWheelMod(event.Modifiers())
		switch {
		case buttons&tcell.WheelUp != 0 && sideways:
			d.LeftCol -= 4
		case buttons&tcell.WheelDown != 0 && sideways:
			d.LeftCol += 4
		case buttons&tcell.WheelUp != 0:
			d.TopLine -= d.mouseScrollLines
		case buttons&tcell.WheelDown != 0:
			d.TopLine += d.mouseScrollLines
		case buttons&tcell.WheelLeft != 0:
			d.LeftCol -= 4
		case buttons&tcell.WheelRight != 0:
			d.LeftCol += 4
		default:
			return d.handlePointer(event)
	}
	return EventIgnored
}

func (d *CommitDetailWidget) handleWheel(event *tcell.EventMouse) EventResult {
	buttons := event.Buttons()
	sideways := widgets.HorizontalWheelMod(event.Modifiers())
	switch {
	case buttons&tcell.WheelUp != 0 && sideways:
		d.LeftCol -= 4
	case buttons&tcell.WheelDown != 0 && sideways:
		d.LeftCol += 4
	case buttons&tcell.WheelUp != 0:
		d.TopLine -= 3
	case buttons&tcell.WheelDown != 0:
		d.TopLine += 3
	case buttons&tcell.WheelLeft != 0:
		d.LeftCol -= 4
	case buttons&tcell.WheelRight != 0:
		d.LeftCol += 4
	default:
		return EventIgnored
	}
	d.navValid = false
	d.clampScroll()
	return EventConsumed
}

func (d *CommitDetailWidget) handlePointer(event *tcell.EventMouse) EventResult {
	buttons := event.Buttons()
	mx, my := event.Position()
	if d.capturedFile >= len(d.Files) {
		d.capturedFile = -1
		d.primaryPressed = false
	}
	if d.capturedFile >= 0 {
		v := d.Files[d.capturedFile].view
		result := EventConsumed
		if v != nil {
			result = v.HandleEvent(event)
		}
		if buttons == tcell.ButtonNone {
			d.capturedFile = -1
			d.primaryPressed = false
			return EventConsumed
		}
		return result
	}
	fileIndex, overFile := d.fileAt(mx, my)
	hoverChanged := d.updateHoveredGap(fileIndex, overFile, mx, my)
	primaryPressed := buttons&tcell.Button1 != 0
	freshPrimaryPress := primaryPressed && !d.primaryPressed
	if buttons == tcell.ButtonNone {
		d.primaryPressed = false
		if d.disclosurePressed {
			d.disclosurePressed = false
			return EventConsumed
		}
	}
	if primaryPressed {
		d.keyboardDisclosure = false
		d.primaryPressed = true
		if d.disclosurePressed {
			return EventConsumed
		}
		if freshPrimaryPress && !d.selecting && pointInCommitDetailRect(mx, my, d.topControl) {
			d.activateDisclosure(d.disclosure(-1, -1))
			d.disclosurePressed = true
			return EventConsumed
		}
		if freshPrimaryPress && !d.selecting && pointInCommitDetailRect(mx, my, d.stickyControl.rect) {
			d.activateDisclosure(d.disclosure(d.stickyControl.fileIndex, -1))
			d.disclosurePressed = true
			return EventConsumed
		}
		if freshPrimaryPress && !d.selecting {
			for _, control := range d.fileControls {
				if pointInCommitDetailRect(mx, my, control.rect) {
					d.activateDisclosure(d.disclosure(control.fileIndex, -1))
					d.disclosurePressed = true
					return EventConsumed
				}
			}
			if overFile {
				if gap, ok := d.Files[fileIndex].view.gapAtPoint(mx, my); ok {
					d.activateDisclosure(d.disclosure(fileIndex, gap))
					d.disclosurePressed = true
					return EventConsumed
				}
			}
		}
		if freshPrimaryPress && !d.selecting && overFile {
			d.hasSelection = false
			d.clearFileSelections(fileIndex)
			result := d.Files[fileIndex].view.HandleEvent(event)
			d.primaryPressed = d.Files[fileIndex].view.pressed
			if result == EventCaptured {
				d.capturedFile = fileIndex
				return EventCaptured
			}
			return EventConsumed
		}
		pos, ok := d.screenToSelection(mx, my)
		if ok {
			if !d.selecting {
				now := time.Now()
				isDoubleClick := now.Sub(d.lastClickTime) < DoubleClickMs*time.Millisecond &&
					pos.Line == d.lastClickPos.Line && pos.Col == d.lastClickPos.Col
				d.lastClickTime = now
				d.lastClickPos = pos
				d.clearFileSelections(-1)
				if isDoubleClick {
					if d.selectWordAt(pos.Line, pos.Col) {
						d.hasSelection = true
					}
					return EventConsumed
				}
				d.selecting = true
				d.hasSelection = true
				d.selection.Anchor = pos
				d.selection.Current = pos
			} else {
				d.selection.Current = pos
			}
			return EventCaptured
		}
	}
	if d.selecting && buttons == tcell.ButtonNone {
		d.selecting = false
		start, end := d.selection.Range()
		if start.Line == end.Line && start.Col == end.Col {
			d.hasSelection = false
		}
		return EventConsumed
	}
	if buttons == tcell.ButtonNone && overFile {
		hoverChanged = d.Files[fileIndex].view.HandleEvent(event) != EventIgnored || hoverChanged
	}
	if hoverChanged {
		return EventConsumed
	}
	return EventIgnored
}

// updateHoveredGap keeps at most one gap row highlighted across all files.
func (d *CommitDetailWidget) updateHoveredGap(fileIndex int, overFile bool, mx, my int) bool {
	changed := false
	for i := range d.Files {
		v := d.Files[i].view
		if v == nil {
			continue
		}
		gap := -1
		if overFile && i == fileIndex {
			if g, ok := v.gapAtPoint(mx, my); ok {
				gap = g
			}
		}
		if v.setHoveredGap(gap) {
			changed = true
		}
	}
	return changed
}

// refreshGapHover updates gap hover for a button release that a scrollbar consumes.
func (d *CommitDetailWidget) refreshGapHover(ev tcell.Event) {
	event, ok := ev.(*tcell.EventMouse)
	if !ok || event.Buttons() != tcell.ButtonNone {
		return
	}
	mx, my := event.Position()
	fileIndex, overFile := d.fileAt(mx, my)
	d.updateHoveredGap(fileIndex, overFile, mx, my)
}

func pointInCommitDetailRect(x, y int, rect Rect) bool {
	return rect.W > 0 && rect.H > 0 && x >= rect.X && x < rect.X+rect.W && y >= rect.Y && y < rect.Y+rect.H
}

// Hunks lists every change block in the detail, in document order across all
// files, including blocks inside collapsed files. A collapsed file keeps its
// blocks listed so a jump can reveal it rather than skip its changes.
func (d *CommitDetailWidget) Hunks() []DiffHunk {
	var hunks []DiffHunk
	for fileIndex, file := range d.Files {
		v := d.fileView(&d.Files[fileIndex])
		if v == nil {
			continue
		}
		hunks = append(hunks, diffHunksInRows(v.Lines, file.Path, fileIndex)...)
	}
	return hunks
}

// HunkAt reports the 1-based index of the change block at or immediately
// before the given file and row, and 0 when the position precedes the first
// block of the first file.
func (d *CommitDetailWidget) HunkAt(fileIndex, row int) int {
	at := 0
	for i, h := range d.Hunks() {
		if h.FileIndex < fileIndex || (h.FileIndex == fileIndex && h.Row <= row) {
			at = i + 1
			continue
		}
		break
	}
	return at
}

// ensureVisualRows rebuilds the screen-row projection when no frame has done
// it yet. Navigation can run from a plugin command before the next render, and
// a stale projection would leave TopLine pointing at the wrong row.
func (d *CommitDetailWidget) ensureVisualRows() {
	w := d.layoutViewW
	if w <= 0 {
		w = max(d.GetRect().W, 0)
	}
	if w <= 0 || (d.visualRowsW == w && len(d.visualRows) > 0) {
		return
	}
	d.visualRows = d.buildVisualRows(w)
	d.visualRowsW = w
	d.totalVisualRows = len(d.visualRows)
}

// viewportFileAndRow reports the file and diff row at the top of the
// viewport. Commit Details has no single cursor across files, so the visible
// position is the navigation position plugins and commands share.
func (d *CommitDetailWidget) ViewportFileAndRow() (fileIndex, row int) {
	if d.navValid && d.navFile >= 0 && d.navFile < len(d.Files) {
		return d.navFile, d.navRow
	}
	d.ensureVisualRows()
	// The sticky heading covers the top row, so the first row a reader can
	// actually see is one below TopLine.
	top := max(d.TopLine, 0)
	bottom := min(top+d.viewH, len(d.visualRows))
	for visualIndex := top + d.stickyRows(); visualIndex < bottom; visualIndex++ {
		visual := d.visualRows[visualIndex]
		if visual.row < 0 || visual.row >= len(d.rows) {
			continue
		}
		r := d.rows[visual.row]
		if r.kind == commitDetailDiffRow {
			return r.fileIndex, d.diffRowAt(visual)
		}
	}
	return 0, -1
}

// stickyRows reports how many screen rows the floating file heading covers.
// Zero when the heading is not drawn, which is the case before the first frame.
func (d *CommitDetailWidget) stickyRows() int {
	if d.stickyRect.H > 0 {
		return d.stickyRect.H
	}
	return 0
}

// diffRowAt converts a screen row into the diff row it shows. A wrapped line
// occupies several screen rows that all point at the same diff row, so the
// wrapped offset cannot be used as a diff row directly.
func (d *CommitDetailWidget) diffRowAt(visual commitDetailVisualRow) int {
	v := d.rowView(visual.row)
	if v == nil {
		return visual.offset
	}
	return v.EmbeddedDiffRowAt(visual.offset)
}

// GoToHunk reveals the file holding the 1-based change block index, moves
// into that file's diff at the block's first row and scrolls it into view.
func (d *CommitDetailWidget) GoToHunk(index int) error {
	hunks := d.Hunks()
	if index < 1 || index > len(hunks) {
		return fmt.Errorf("hunk %d out of range (1-%d)", index, len(hunks))
	}
	target := hunks[index-1]
	if target.FileIndex >= 0 && target.FileIndex < len(d.collapsedFiles) && d.collapsedFiles[target.FileIndex] {
		d.collapsedFiles[target.FileIndex] = false
		d.afterCollapseChange()
	}
	if v := d.fileView(&d.Files[target.FileIndex]); v != nil {
		if err := v.GoToHunk(1 + indexInFile(hunks, index-1)); err != nil {
			return err
		}
	}
	d.navFile, d.navRow, d.navValid = target.FileIndex, target.Row, true
	d.scrollToFileHunk(target.FileIndex, target.Row)
	return nil
}

// indexInFile counts how many blocks precede flat in its own file, so the
// per-file diff widget can address the same block with a local index.
func indexInFile(hunks []DiffHunk, flat int) int {
	fileIndex := hunks[flat].FileIndex
	n := 0
	for i := range flat {
		if hunks[i].FileIndex == fileIndex {
			n++
		}
	}
	return n
}

func (d *CommitDetailWidget) scrollToFileHunk(fileIndex, row int) {
	d.ensureVisualRows()
	for visualIndex, visual := range d.visualRows {
		if visual.row < 0 || visual.row >= len(d.rows) {
			continue
		}
		r := d.rows[visual.row]
		if r.kind != commitDetailDiffRow || r.fileIndex != fileIndex {
			continue
		}
		if d.diffRowAt(visual) != row {
			continue
		}
		// The target can need a sticky heading even when the previous frame did not.
		top := max(visualIndex-1, 0)
		d.TopLine = top
		d.clampScroll()
		return
	}
}
