package app

import (
	"testing"
	"time"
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

func TestCrashRetryDiscardsSupersededServer(t *testing.T) {
	prev := lspCrashAfterFunc
	t.Cleanup(func() { lspCrashAfterFunc = prev })
	lspCrashAfterFunc = func(time.Duration, func()) {}
	a := &App{}
	pin := lspPin{server: "fake", root: "root"}
	a.lspDocs.docs = map[lspDocumentKey]*lspDocument{{path: "file", server: pin.server}: {root: pin.root}}
	stillCrashed := true
	a.handleLSPRootCrashed(&LSPRootCrashed{Server: pin.server, Root: pin.root, StillCrashed: func() bool { return stillCrashed }})
	retry := a.lspCrashRetries[pin]
	if !retry.pending {
		t.Fatal("missing crash retry")
	}
	stillCrashed = false
	a.handleLSPCrashRetry(&LSPCrashRetry{Server: pin.server, Root: pin.root, Generation: retry.generation})
	if _, ok := a.lspCrashRetries[pin]; ok || a.lspDocs.isRestarting(pin.server) {
		t.Fatal("superseded crash restarted the replacement or retained its retry")
	}
}
