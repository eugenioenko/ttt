package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/gdamore/tcell/v3"
)

func TestSnippetSkippingClosersPreservesRemainingStops(t *testing.T) {
	stop := func(index, start, end int) SnippetStop {
		return SnippetStop{Index: index, StartCol: start, EndCol: end}
	}
	for _, tc := range []struct {
		name       string
		line       string
		stops      []SnippetStop
		typed      string
		want       string
		nextStart  int
		nextEnd    int
		finalIndex bool
	}{
		{
			name:      "final stop before current",
			line:      `import {  } from "module"`,
			stops:     []SnippetStop{stop(0, 9, 9), stop(1, 18, 24)},
			typed:     `react"`,
			want:      `import {  } from "react"`,
			nextStart: 9, nextEnd: 9, finalIndex: true,
		},
		{
			name:      "implicit final stop",
			line:      "const value = wrap(arg)",
			stops:     []SnippetStop{stop(2, 6, 11), stop(1, 19, 22), stop(0, 23, 23)},
			typed:     "x)",
			want:      "const value = wrap(x)",
			nextStart: 6, nextEnd: 11,
		},
		{
			name:      "chained closers",
			line:      `const v = fn("arg")`,
			stops:     []SnippetStop{stop(2, 6, 7), stop(1, 14, 17), stop(0, 19, 19)},
			typed:     `x")`,
			want:      `const v = fn("x")`,
			nextStart: 6, nextEnd: 7,
		},
		{
			name:      "chained closers before earlier final stop",
			line:      `f(, ["arg"])`,
			stops:     []SnippetStop{stop(0, 3, 3), stop(1, 6, 9)},
			typed:     `x"])`,
			want:      `f(, ["x"])`,
			nextStart: 3, nextEnd: 3, finalIndex: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSnippetTestEditor(tc.line)
			e.AutoClosing = config.DefaultAutoClosingSettings()
			e.StartSnippet(tc.stops)
			for _, st := range tc.stops {
				if st.Index == 1 {
					e.Cursor.Col = st.EndCol
					e.Selection.Start(0, st.StartCol)
				}
			}
			for _, r := range tc.typed {
				e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
			}
			if got := e.Buf.Lines[0]; got != tc.want || e.Cursor.Col != len([]rune(tc.want)) {
				t.Fatalf("buffer = %q, cursor = %d; want %q at %d", got, e.Cursor.Col, tc.want, len([]rune(tc.want)))
			}
			if !e.SnippetActive() {
				t.Fatal("snippet ended before remaining stops")
			}
			pressSnippetKey(e, tcell.KeyTab)
			if e.Cursor.Col != tc.nextEnd {
				t.Fatalf("next cursor = %d, want %d; buffer = %q", e.Cursor.Col, tc.nextEnd, e.Buf.Lines[0])
			}
			if tc.finalIndex {
				if e.SnippetActive() {
					t.Fatal("final stop did not end snippet")
				}
			} else if !e.SnippetActive() || !e.Selection.Active || e.Selection.Anchor.Col != tc.nextStart {
				t.Fatalf("next placeholder not selected: %+v", e.Selection)
			}
			if e.Buf.Lines[0] != tc.want {
				t.Fatalf("navigation changed buffer: %q", e.Buf.Lines[0])
			}
		})
	}
}

func TestSnippetChainedClosersFinishAndEndWhenCursorLeaves(t *testing.T) {
	for _, leave := range []bool{false, true} {
		e := newSnippetTestEditor(`f("arg")`)
		e.AutoClosing = config.DefaultAutoClosingSettings()
		final := 8
		if leave {
			final = 0
		}
		e.StartSnippet([]SnippetStop{
			{Index: 1, StartCol: 3, EndCol: 6},
			{Index: 0, StartCol: final, EndCol: final},
		})
		e.Cursor.Col = 6
		e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, `"`, 0))
		if !e.SnippetActive() || e.Cursor.Col != 7 {
			t.Fatalf("after first closer: cursor=%+v active=%v", e.Cursor, e.SnippetActive())
		}
		if leave {
			pressSnippetKey(e, tcell.KeyRight)
		} else {
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, ")", 0))
		}
		if e.SnippetActive() || e.Cursor.Col != 8 || e.Buf.Lines[0] != `f("arg")` {
			t.Fatalf("leave=%v: buffer=%q cursor=%+v active=%v", leave, e.Buf.Lines[0], e.Cursor, e.SnippetActive())
		}
	}
}
