package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func completionLabels(items []CompletionItem) []string {
	labels := make([]string, len(items))
	for i, it := range items {
		labels[i] = it.Label
	}
	return labels
}

func itemsWithSortText(sortText string, labels ...string) []CompletionItem {
	items := make([]CompletionItem, len(labels))
	for i, l := range labels {
		items[i] = CompletionItem{Label: l, SortText: sortText}
	}
	return items
}

func TestFilterCompletionsOrder(t *testing.T) {
	tests := []struct {
		name   string
		items  []CompletionItem
		prefix string
		want   []string
	}{
		{
			name:   "same case prefix wins a sortText tie",
			items:  itemsWithSortText("15", "StringIterator", "String", "StructuredSerializeOptions", "StreamPipeOptions", "StringConstructor", "string"),
			prefix: "str",
			want:   []string{"string", "String", "StringIterator", "StreamPipeOptions", "StringConstructor", "StructuredSerializeOptions"},
		},
		{
			name:   "lowercase keywords before types",
			items:  itemsWithSortText("15", "NodeIterator", "number", "never", "null", "NonNullable"),
			prefix: "n",
			want:   []string{"null", "never", "number", "NonNullable", "NodeIterator"},
		},
		{
			name: "lower sortText beats a case match",
			items: []CompletionItem{
				{Label: "string", SortText: "15"},
				{Label: "Str", SortText: "10"},
			},
			prefix: "str",
			want:   []string{"Str", "string"},
		},
		{
			name:   "empty sortText uses the same tie-breaks",
			items:  itemsWithSortText("", "StringIterator", "String", "const", "string", "console"),
			prefix: "",
			want:   []string{"console", "const", "String", "string", "StringIterator"},
		},
		{
			name:   "empty sortText with a typed prefix",
			items:  itemsWithSortText("", "StringIterator", "String", "string"),
			prefix: "str",
			want:   []string{"string", "String", "StringIterator"},
		},
		{
			name: "empty prefix sorts everything by sortText then label",
			items: []CompletionItem{
				{Label: "toString", SortText: "11"},
				{Label: "length", SortText: "11"},
				{Label: "at", SortText: "11"},
				{Label: "local", SortText: "10"},
			},
			prefix: "",
			want:   []string{"local", "at", "length", "toString"},
		},
		{
			name: "filterText drives the case check",
			items: []CompletionItem{
				{Label: "aaa", FilterText: "String", SortText: "15"},
				{Label: "bbb", FilterText: "string", SortText: "15"},
			},
			prefix: "str",
			want:   []string{"bbb", "aaa"},
		},
		{
			name: "the exact word comes first",
			items: []CompletionItem{
				{Label: "UserActivation", SortText: "15"},
				{Label: "user", SortText: "15"},
				{Label: "User", SortText: "16"},
			},
			prefix: "User",
			want:   []string{"User", "UserActivation", "user"},
		},
		{
			name: "a name that only filters like the word keeps the server's order",
			items: []CompletionItem{
				{Label: "le(as PartialOrd)", FilterText: "le", SortText: "80000000"},
				{Label: "len", SortText: "7ffffff6"},
			},
			prefix: "le",
			want:   []string{"len", "le(as PartialOrd)"},
		},
		{
			name: "the exact word comes first after an opening quote",
			items: []CompletionItem{
				{Label: "addressLocal", SortText: "15", FilterPrefix: `"`, FilterPrefixOpt: true},
				{Label: "address", SortText: "16", FilterPrefix: `"`, FilterPrefixOpt: true},
			},
			prefix: "address",
			want:   []string{"address", "addressLocal"},
		},
		{
			name: "a match of the whole attribute comes first",
			items: []CompletionItem{
				{Label: "Clipboard", SortText: "10"},
				{Label: "on:click", SortText: "15", FilterPrefix: "on:"},
			},
			prefix: "cli",
			want:   []string{"on:click", "Clipboard"},
		},
		{
			name:   "a quoted key matches without its quote",
			items:  []CompletionItem{{Label: "color", FilterText: `"color"`}, {Label: "size", FilterText: `"size"`}},
			prefix: "co",
			want:   []string{"color"},
		},
		{
			name:   "non matching items are still dropped",
			items:  itemsWithSortText("15", "string", "number"),
			prefix: "str",
			want:   []string{"string"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := completionLabels(FilterCompletions(tt.items, tt.prefix))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFilterCompletionsDoesNotReorderInput(t *testing.T) {
	items := itemsWithSortText("15", "b", "a")
	FilterCompletions(items, "")
	if got := completionLabels(items); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Fatalf("input reordered: %v", got)
	}
}

func TestAutocompleteDetailFullwidthLayout(t *testing.T) {
	t.Run("detail ending in fullwidth glyph fits inside right border", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: "print", Detail: "abc界"}}, 0, 0)
		if got := w.menuWidth(); got != 17 {
			t.Fatalf("menuWidth() = %d, want 17", got)
		}

		cells := makeGrid(40, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 40, H: 10}))

		row := cells[2]
		want := map[int]rune{
			11: 'a',
			12: 'b',
			13: 'c',
			14: '界',
			15: ' ',
			16: '│',
		}
		for col, wantCh := range want {
			if row[col].Ch != wantCh {
				t.Errorf("col %d = %q, want %q", col, row[col].Ch, wantCh)
			}
		}
	})

	t.Run("consecutive fullwidth glyphs advance by display width", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: "print", Detail: "函数fn"}}, 0, 0)
		if got := w.menuWidth(); got != 18 {
			t.Fatalf("menuWidth() = %d, want 18", got)
		}

		cells := makeGrid(40, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 40, H: 10}))

		row := cells[2]
		want := map[int]rune{
			11: '函',
			12: ' ',
			13: '数',
			14: ' ',
			15: 'f',
			16: 'n',
			17: '│',
		}
		for col, wantCh := range want {
			if row[col].Ch != wantCh {
				t.Errorf("col %d = %q, want %q", col, row[col].Ch, wantCh)
			}
		}
	})

	t.Run("wide label positions detail after display width", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: "函数名", Detail: "int"}}, 0, 0)
		if got := w.menuWidth(); got != 16 {
			t.Fatalf("menuWidth() = %d, want 16", got)
		}

		cells := makeGrid(40, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 40, H: 10}))

		row := cells[2]
		want := map[int]rune{
			4:  '函',
			6:  '数',
			8:  '名',
			10: ' ',
			11: ' ',
			12: 'i',
			13: 'n',
			14: 't',
			15: '│',
		}
		for col, wantCh := range want {
			if row[col].Ch != wantCh {
				t.Errorf("col %d = %q, want %q", col, row[col].Ch, wantCh)
			}
		}
	})

	t.Run("long wide label is truncated to retain full detail", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: strings.Repeat("界", 27), Detail: "xyz"}}, 0, 0)

		cells := makeGrid(70, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 70, H: 10}))

		row := cells[2]
		if row[54].Ch != '…' {
			t.Errorf("col 54 = %q, want ellipsis", row[54].Ch)
		}
		if row[56].Ch != 'x' || row[58].Ch != 'z' {
			t.Error("full detail was not retained")
		}
		if row[59].Ch != '│' {
			t.Errorf("col 59 = %q, want '│'", row[59].Ch)
		}
	})

	t.Run("fullwidth detail rune at clip edge does not bleed onto right border", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: strings.Repeat("a", 52), Detail: "x界"}}, 0, 0)

		cells := makeGrid(80, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 80, H: 10}))

		row := cells[2]
		if row[56].Ch != 'x' || row[57].Ch != '界' {
			t.Error("full detail was not retained")
		}
		if row[58].Ch != ' ' {
			t.Errorf("col 58 = %q, want ' '", row[58].Ch)
		}
		if row[58].Style != term.StylePaletteSelected {
			t.Errorf("col 58 Style = %v, want StylePaletteSelected", row[58].Style)
		}
		if row[59].Ch != '│' {
			t.Errorf("col 59 = %q, want '│'", row[59].Ch)
		}
	})

	t.Run("fullwidth detail rune at clip edge does not bleed onto scrollbar", func(t *testing.T) {
		items := make([]CompletionItem, defaultMaxVisible+2)
		items[0] = CompletionItem{Label: strings.Repeat("a", 52), Detail: "x界"}
		for i := 1; i < len(items); i++ {
			items[i] = CompletionItem{Label: "item"}
		}
		w := NewAutocompleteWidget(items, 0, 0)

		cells := makeGrid(80, 20)
		w.Render(NewRenderSurface(cells, Rect{W: 80, H: 20}))

		// Scrollbar sits at col 59, right border at col 60.
		row := cells[2]
		if row[56].Ch != 'x' || row[57].Ch != '界' {
			t.Error("full detail was not retained")
		}
		if row[58].Ch != ' ' {
			t.Errorf("col 58 = %q, want ' '", row[58].Ch)
		}
		if row[60].Ch != '│' {
			t.Errorf("col 60 = %q, want '│'", row[60].Ch)
		}
	})

	t.Run("fullwidth detail rune does not bleed past narrow surface edge", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: "print", Detail: "abc界"}}, 0, 0)

		cells := makeGrid(15, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 15, H: 10}))

		row := cells[2]
		want := map[int]rune{
			10: 'a',
			11: 'b',
			12: 'c',
			13: '…',
			14: '│',
		}
		for col, wantCh := range want {
			if row[col].Ch != wantCh {
				t.Errorf("col %d = %q, want %q", col, row[col].Ch, wantCh)
			}
		}
	})

	t.Run("ascii label and detail layout stays unchanged", func(t *testing.T) {
		w := NewAutocompleteWidget([]CompletionItem{{Label: "printf", Detail: "func(string)"}}, 0, 0)
		if got := w.menuWidth(); got != 25 {
			t.Fatalf("menuWidth() = %d, want 25", got)
		}

		cells := makeGrid(40, 10)
		w.Render(NewRenderSurface(cells, Rect{W: 40, H: 10}))

		row := cells[2]
		for i, ch := range "func(string)" {
			if row[12+i].Ch != ch {
				t.Errorf("col %d = %q, want %q", 12+i, row[12+i].Ch, ch)
			}
		}
		if row[24].Ch != '│' {
			t.Errorf("col 24 = %q, want '│'", row[24].Ch)
		}
	})
}

func TestAutocompleteFitsPaneAndPreservesSelection(t *testing.T) {
	for _, label := range []string{strings.Repeat("a", 80), strings.Repeat("界", 40)} {
		for _, width := range []int{2, 4, 8, 20, 35} {
			for _, count := range []int{1, 12} {
				items := make([]CompletionItem, count)
				for i := range items {
					items[i] = CompletionItem{Label: label, Detail: "string", InsertText: "full insertion"}
				}
				w := NewAutocompleteWidget(items, width-1, 0)
				cells := makeGrid(60, 20)
				w.Render(NewRenderSurface(cells, Rect{X: 3, Y: 2, W: width, H: 15}))
				r := w.GetRect()
				if r.X < 3 || r.X+r.W > 3+width {
					t.Fatalf("width %d: popup outside pane: %+v", width, r)
				}
				for y := r.Y + 1; y < r.Y+r.H-1; y++ {
					if cells[y][r.X].Ch != '│' || cells[y][r.X+r.W-1].Ch != '│' {
						t.Fatalf("width %d: missing row %d border", width, y)
					}
				}
				if width >= 35 {
					row := cells[r.Y+1]
					end := r.X + r.W - 1
					if count > defaultMaxVisible {
						end--
					}
					for i, ch := range "string" {
						if row[end-6+i].Ch != ch {
							t.Fatalf("width %d: detail is not right-aligned", width)
						}
					}
					ellipsis := false
					for x := r.X + 4; x < end-6; x++ {
						if row[x].Ch == '…' {
							ellipsis = true
						}
					}
					if !ellipsis {
						t.Fatalf("width %d: missing label ellipsis", width)
					}
				}
				var selected CompletionItem
				w.OnSelect = func(it CompletionItem) { selected = it }
				w.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
				if !reflect.DeepEqual(selected, items[0]) {
					t.Fatal("display truncation changed selected completion")
				}
			}
		}
	}
}

func TestAutocompleteTruncatesDetailAfterReservingLabel(t *testing.T) {
	w := NewAutocompleteWidget([]CompletionItem{{Label: strings.Repeat("a", 60), Detail: strings.Repeat("界", 30)}}, 0, 0)
	cells := makeGrid(30, 10)
	w.Render(NewRenderSurface(cells, Rect{W: 30, H: 10}))
	row := cells[2]
	for x := 4; x < 18; x++ {
		if row[x].Ch != 'a' {
			t.Fatalf("label lost its reserved columns at %d", x)
		}
	}
	if row[18].Ch != '…' || row[19].Ch != ' ' || row[28].Ch != '…' || row[29].Ch != '│' {
		t.Fatal("label/detail truncation or right border missing")
	}
	if row[27].Ch != ' ' {
		t.Fatal("wide detail split at its ellipsis")
	}
}

func TestAutocompleteKeepsNamesReadableNextToLongDetails(t *testing.T) {
	long := strings.Repeat("n", 70)
	w := NewAutocompleteWidget([]CompletionItem{
		{Label: "GroupNamesByUserID", Detail: "func(userID string) ([]string, error)"},
		{Label: "GroupNamesByUserIDs", Detail: "func(userIDs []string) (map[string][]string, error)"},
	}, 0, 0)
	cells := makeGrid(120, 10)
	w.Render(NewRenderSurface(cells, Rect{W: 120, H: 10}))
	for i, want := range []string{"GroupNamesByUserID ", "GroupNamesByUserIDs func(userIDs"} {
		if row := cellsText(cells[2+i]); !strings.Contains(row, want) {
			t.Errorf("row %d = %q, want %q", i, row, want)
		}
	}

	w = NewAutocompleteWidget([]CompletionItem{{Label: long}}, 0, 0)
	cells = makeGrid(120, 10)
	w.Render(NewRenderSurface(cells, Rect{W: 120, H: 10}))
	if row := cellsText(cells[2]); !strings.Contains(row, long) {
		t.Errorf("long name is cut although there is room: %q", row)
	}
}

func cellsText(row []term.Cell) string {
	var b strings.Builder
	for _, c := range row {
		if c.Ch == 0 {
			b.WriteByte(' ')
		} else {
			b.WriteRune(c.Ch)
		}
	}
	return b.String()
}
