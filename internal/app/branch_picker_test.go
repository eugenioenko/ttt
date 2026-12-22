package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/git"
)

func TestBranchItemsLabelsAndOrder(t *testing.T) {
	branches := []git.BranchInfo{
		{Name: "alpha", Local: true, Current: true},
		{Name: "beta", Local: true},
		{Name: "origin/gamma"},
	}

	items := branchItems(branches)
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	if want := []string{"alpha", "beta", "origin/gamma"}; !slices.Equal(ids, want) {
		t.Fatalf("item IDs = %v, want %v", ids, want)
	}
	if !strings.Contains(items[0].Label, "alpha") || !strings.Contains(items[0].Label, "(current)") {
		t.Errorf("current branch label = %q, want the name marked current", items[0].Label)
	}
	if items[1].Label != "beta" || items[2].Label != "origin/gamma" {
		t.Errorf("plain labels = %q, %q, want bare branch names", items[1].Label, items[2].Label)
	}
}
