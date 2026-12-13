package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func branchPickerIDs(p *branchPickerWidget) []string {
	ids := make([]string, len(p.sel.Config.Items))
	for i, item := range p.sel.Config.Items {
		ids[i] = item.ID
	}
	return ids
}

func TestShutdownGitReadsCancelsBranchPicker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	app := &App{branchPicker: &branchPickerWidget{cancel: cancel}}

	app.ShutdownGitReads()

	if ctx.Err() == nil {
		t.Fatal("picker context not cancelled on shutdown")
	}
	if app.branchPicker != nil {
		t.Fatal("branchPicker not cleared on shutdown")
	}
}

func TestBranchItemsWorktreeColumns(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "one", Local: true, WorktreePath: "/tmp/wt-one", WorktreeDirty: true, SizeBytes: 2048, LastCommit: time.Unix(300, 0)},
		{Name: "two", Local: true, WorktreePath: "/tmp/wt-two", SizeBytes: 0, LastCommit: time.Unix(200, 0)},
		{Name: "three", Local: true, SizeBytes: 512, LastCommit: time.Unix(100, 0)},
	}

	loaded := branchItems(branches, true)
	labels := make([]string, len(loaded))
	for i, item := range loaded {
		labels[i] = item.Label
	}
	if !strings.Contains(labels[0], "dirty") || !strings.Contains(labels[0], "2.0 KB") {
		t.Errorf("dirty worktree label = %q, want dirty status and worktree size", labels[0])
	}
	if !strings.Contains(labels[1], "clean") {
		t.Errorf("clean worktree label = %q, want clean status", labels[1])
	}
	if strings.Contains(labels[2], "dirty") || strings.Contains(labels[2], "clean") {
		t.Errorf("branch without worktree label = %q, want no worktree status", labels[2])
	}

	pending := branchItems(branches, false)
	if !strings.Contains(pending[0].Label, "…") || strings.Contains(pending[0].Label, "dirty") {
		t.Errorf("pending label = %q, want placeholder while details load", pending[0].Label)
	}
}

func TestBranchPickerRefreshPreservesHighlight(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "alpha", Local: true, LastCommit: time.Unix(300, 0)},
		{Name: "beta", Local: true, LastCommit: time.Unix(200, 0)},
		{Name: "gamma", Local: true, LastCommit: time.Unix(100, 0)},
	}
	var picker *branchPickerWidget
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items: branchItems(sortedBranches(branches, branchSortDate, false), true),
		OnChange: func(id string) {
			if picker != nil {
				picker.highlightID = id
			}
		},
	})
	picker = &branchPickerWidget{sel: sel, branches: branches, mode: branchSortDate}

	picker.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if picker.highlightID != "beta" {
		t.Fatalf("highlightID = %q, want beta after Down", picker.highlightID)
	}

	picker.setBranches(branches)
	if got := sel.SelectedID(); got != "beta" {
		t.Fatalf("selected after metadata refresh = %q, want beta preserved", got)
	}
}

func TestBranchPickerSortModesAndReverse(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "alpha", Local: true, LastCommit: time.Unix(300, 0), SizeBytes: 10},
		{Name: "beta", Local: true, LastCommit: time.Unix(100, 0), SizeBytes: 30},
		{Name: "origin/gamma", Local: false, LastCommit: time.Unix(200, 0)},
	}
	newPicker := func() *branchPickerWidget {
		sel := widgets.NewSelectWidget(widgets.SelectConfig{
			Items: branchItems(sortedBranches(branches, branchSortDate, false), true),
		})
		return &branchPickerWidget{sel: sel, branches: branches, mode: branchSortDate}
	}

	picker := newPicker()
	if got, want := branchPickerIDs(picker), []string{"alpha", "origin/gamma", "beta"}; !slices.Equal(got, want) {
		t.Fatalf("default date order = %v, want %v", got, want)
	}

	picker.setSortMode(branchSortDate)
	if got, want := branchPickerIDs(picker), []string{"beta", "origin/gamma", "alpha"}; !slices.Equal(got, want) {
		t.Fatalf("reversed date order = %v, want %v", got, want)
	}

	picker.setSortMode(branchSortName)
	if got, want := branchPickerIDs(picker), []string{"alpha", "beta", "origin/gamma"}; !slices.Equal(got, want) {
		t.Fatalf("name order = %v, want %v (switching mode must reset direction)", got, want)
	}

	picker.setSortMode(branchSortName)
	if got, want := branchPickerIDs(picker), []string{"origin/gamma", "beta", "alpha"}; !slices.Equal(got, want) {
		t.Fatalf("reversed name order = %v, want %v", got, want)
	}

	picker.setSortMode(branchSortSize)
	if got, want := branchPickerIDs(picker), []string{"beta", "alpha", "origin/gamma"}; !slices.Equal(got, want) {
		t.Fatalf("size order = %v, want %v", got, want)
	}
}

func TestBranchPickerTypeFilterAndTabIgnored(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "alpha", Local: true, LastCommit: time.Unix(300, 0)},
		{Name: "origin/gamma", Local: false, LastCommit: time.Unix(200, 0)},
	}
	var picker *branchPickerWidget
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items: branchItems(sortedBranches(branches, branchSortDate, false), true),
		OnChange: func(id string) {
			if picker != nil {
				picker.highlightID = id
			}
		},
		OnFilterTextChanged: func() {
			if picker != nil {
				picker.applyTypePrefix()
			}
		},
	})
	picker = &branchPickerWidget{sel: sel, branches: branches, mode: branchSortDate}
	picker.SetFocused(true)

	picker.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	picker.HandleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModShift))
	if picker.mode != branchSortDate || picker.reverse || picker.typeFilter != branchTypeAll {
		t.Fatalf("Tab/Shift+Tab changed picker state: mode=%d reverse=%v type=%d", picker.mode, picker.reverse, picker.typeFilter)
	}

	typeText := func(text string) {
		for _, r := range text {
			picker.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
	}

	typeText("remote:")
	if got, want := branchPickerIDs(picker), []string{"origin/gamma"}; !slices.Equal(got, want) {
		t.Fatalf("remote: items = %v, want %v", got, want)
	}
	if text := picker.sel.FilterText(); text != "" {
		t.Fatalf("filter text after prefix = %q, want stripped", text)
	}

	typeText("local:")
	if got, want := branchPickerIDs(picker), []string{"alpha"}; !slices.Equal(got, want) {
		t.Fatalf("local: items = %v, want %v", got, want)
	}

	typeText("all:")
	if got, want := branchPickerIDs(picker), []string{"alpha", "origin/gamma"}; !slices.Equal(got, want) {
		t.Fatalf("all: items = %v, want %v", got, want)
	}
}

func TestBranchPickerButtonRowKeepsFilterWhenSorting(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "alpha", Local: true, LastCommit: time.Unix(300, 0)},
		{Name: "origin/gamma", Local: false, LastCommit: time.Unix(200, 0)},
	}
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items: branchItems(sortedBranches(branches, branchSortDate, false), true),
	})
	picker := &branchPickerWidget{sel: sel, branches: branches, mode: branchSortDate}
	picker.SetRect(widgets.Rect{X: 0, Y: 0, W: 110, H: 20})
	picker.layoutButtons()

	click := func(group, value int) {
		t.Helper()
		for _, button := range picker.buttons {
			if button.group == group && button.value == value {
				picker.HandleEvent(tcell.NewEventMouse((button.x0+button.x1)/2, picker.buttonY, tcell.Button1, tcell.ModNone))
				return
			}
		}
		t.Fatalf("button group=%d value=%d not found in %v", group, value, picker.buttons)
	}

	click(branchButtonType, branchTypeRemote)
	if picker.typeFilter != branchTypeRemote {
		t.Fatalf("after Remote click typeFilter = %d, want remote", picker.typeFilter)
	}

	click(branchButtonSort, branchSortDate)
	if picker.typeFilter != branchTypeRemote {
		t.Fatalf("after Date click typeFilter = %d, want remote filter to stay active", picker.typeFilter)
	}
	if !picker.reverse {
		t.Fatal("clicking the active sort button again must reverse the order")
	}
	if got, want := branchPickerIDs(picker), []string{"origin/gamma"}; !slices.Equal(got, want) {
		t.Fatalf("items after Remote + Date = %v, want %v", got, want)
	}
}
