package app

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestCrashWindowSurvivesSecondAttempt(t *testing.T) {
	prev := lspCrashAfterFunc
	t.Cleanup(func() { lspCrashAfterFunc = prev })
	var delays []time.Duration
	lspCrashAfterFunc = func(d time.Duration, _ func()) { delays = append(delays, d) }
	a := &App{}
	pin := lspPin{server: "fake", root: "root"}
	a.lspDocs.docs = map[lspDocumentKey]*lspDocument{{path: "file", server: pin.server}: {root: pin.root}}
	event := &LSPRootCrashed{Server: pin.server, Root: pin.root, StillCrashed: func() bool { return true }}
	a.handleLSPRootCrashed(event)
	first := a.lspCrashRetries[pin]
	first.pending = false
	a.lspCrashRetries[pin] = first
	a.handleLSPRootCrashed(event)
	second := a.lspCrashRetries[pin]
	if second.generation == first.generation || len(delays) != 3 || delays[2] != 5*time.Second {
		t.Fatalf("second attempt = %+v, timers = %v", second, delays)
	}
	expiry := &LSPCrashRetryWindowExpired{Server: pin.server, Root: pin.root, Generation: first.generation}
	a.handleLSPCrashRetryWindowExpired(expiry)
	if got := a.lspCrashRetries[pin]; !got.windowExpired || !got.pending || got.generation != second.generation {
		t.Fatalf("pending retry at expiry = %+v", got)
	}
	second.pending = false
	a.lspCrashRetries[pin] = second
	a.handleLSPCrashRetryWindowExpired(expiry)
	if _, ok := a.lspCrashRetries[pin]; ok {
		t.Fatal("second attempt prevented window expiry")
	}
	a.handleLSPRootCrashed(event)
	a.handleLSPCrashRetryWindowExpired(expiry)
	if got := a.lspCrashRetries[pin]; got.attempts != 1 || got.windowExpired || delays[3] != time.Second {
		t.Fatalf("new window = %+v, timers = %v", got, delays)
	}
}

func TestSupersededCrashRetryBudget(t *testing.T) {
	for _, tc := range []struct {
		name                string
		timerFirst, expired bool
		wantDelay           time.Duration
	}{
		{"timer first", true, false, 5 * time.Second},
		{"replacement crash first", false, false, 5 * time.Second},
		{"expired window, timer first", true, true, time.Second},
		{"expired window, replacement crash first", false, true, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := lspCrashAfterFunc
			t.Cleanup(func() { lspCrashAfterFunc = prev })
			var delays []time.Duration
			var fireRetry func()
			lspCrashAfterFunc = func(d time.Duration, fire func()) {
				if d != lspCrashWindow {
					delays = append(delays, d)
					fireRetry = fire
				}
			}
			sim := term.NewSimScreen()
			if err := sim.Init(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(sim.Fini)
			a := &App{Screen: term.NewTcellScreenFrom(sim)}
			pin := lspPin{server: "fake", root: "root"}
			a.lspDocs.docs = map[lspDocumentKey]*lspDocument{{path: "file", server: pin.server}: {root: pin.root}}
			current := true
			a.handleLSPRootCrashed(&LSPRootCrashed{Server: pin.server, Root: pin.root, StillCrashed: func() bool { return current }})
			old := a.lspCrashRetries[pin]
			if tc.expired {
				a.handleLSPCrashRetryWindowExpired(&LSPCrashRetryWindowExpired{Server: pin.server, Root: pin.root, Generation: old.windowGeneration})
			}
			current = false
			if fireRetry == nil {
				t.Fatal("no retry timer scheduled")
			}
			fireRetry()
			event := a.Screen.TryPollEvent()
			interrupt, ok := event.(*tcell.EventInterrupt)
			if !ok {
				t.Fatalf("retry timer posted %T, want interrupt", event)
			}
			timer, ok := interrupt.Data().(*LSPCrashRetry)
			want := LSPCrashRetry{Server: pin.server, Root: pin.root, Generation: old.generation}
			if !ok || timer == nil || *timer != want {
				t.Fatalf("retry payload = %#v, want %+v", interrupt.Data(), want)
			}
			if tc.timerFirst {
				a.handleLSPCrashRetry(timer)
			}
			a.handleLSPRootCrashed(&LSPRootCrashed{Server: pin.server, Root: pin.root, StillCrashed: func() bool { return true }})
			if !tc.timerFirst {
				a.handleLSPCrashRetry(timer)
			}
			if len(delays) != 2 || delays[1] != tc.wantDelay {
				t.Fatalf("retry delays = %v; want [1s %v]", delays, tc.wantDelay)
			}
			next := a.lspCrashRetries[pin]
			if !next.pending || a.lspDocs.isRestarting(pin.server) || (old.windowGeneration == next.windowGeneration) == tc.expired {
				t.Fatalf("unexpected replacement retry: %+v", next)
			}
		})
	}
}
