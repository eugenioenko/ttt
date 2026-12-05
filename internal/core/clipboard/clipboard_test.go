package clipboard

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func init() {
	DisableSystem()
}

func TestSetGet(t *testing.T) {
	Set("hello")
	if got := Get(); got != "hello" {
		t.Fatalf("expected 'hello', got %q", got)
	}
}

func TestOverwrite(t *testing.T) {
	Set("first")
	Set("second")
	if got := Get(); got != "second" {
		t.Fatalf("expected 'second', got %q", got)
	}
}

func TestEmpty(t *testing.T) {
	Set("")
	if got := Get(); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestAsyncSetSupersedesStalledWriteAndResolvesPerWriteDone(t *testing.T) {
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseSecond := make(chan struct{})
	var mu sync.Mutex
	var published []string

	restore := SetSystemBackend(&SystemBackend{
		Timeout: time.Second,
		Write: func(ctx context.Context, text string) error {
			switch text {
			case "first":
				close(firstStarted)
				<-ctx.Done()
				return ctx.Err()
			case "second":
				close(secondStarted)
				select {
				case <-releaseSecond:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			mu.Lock()
			published = append(published, text)
			mu.Unlock()
			return nil
		},
	})
	defer restore()

	start := time.Now()
	Set("first")
	firstDone := WriteDone()
	<-firstStarted
	Set("second")
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("Set blocked for %s", elapsed)
	}
	<-secondStarted

	// The superseded first write's channel must resolve even while the second stays blocked.
	select {
	case <-firstDone:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("superseded write WriteDone did not resolve promptly")
	}

	Set("third")
	close(releaseSecond)
	<-WriteDone()

	mu.Lock()
	defer mu.Unlock()
	if len(published) == 0 || published[len(published)-1] != "third" {
		t.Fatalf("published = %v, want final value %q", published, "third")
	}
}

func TestSetWithoutHelperCancelsInFlightWrite(t *testing.T) {
	var hasHelper atomic.Bool
	hasHelper.Store(true)
	started := make(chan struct{})
	canceled := make(chan struct{})

	s := &store{
		oscEnabled: true,
		storeState: storeState{
			useSystem: true,
			cfg: storeConfig{
				now:         time.Now,
				timeout:     time.Second,
				backoffBase: clipboardBackoffBase,
				backoffMax:  clipboardBackoffMax,
				findCopy: func() (string, []string) {
					if hasHelper.Load() {
						return "custom", nil
					}
					return "", nil
				},
				findPaste: func() (string, []string) { return "", nil },
				runCopy: func(ctx context.Context, _ string, _ []string, _ string) error {
					close(started)
					<-ctx.Done()
					close(canceled)
					return ctx.Err()
				},
			},
		},
	}
	var osc bytes.Buffer
	s.setOSCWriter(&osc)

	firstDone := s.set("one")
	<-started

	hasHelper.Store(false)
	s.set("two")

	select {
	case <-canceled:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("in-flight write was not canceled when newer Set had no native helper")
	}
	select {
	case <-firstDone:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("superseded write channel did not close")
	}
	wantTwo := "\033]52;c;" + base64.StdEncoding.EncodeToString([]byte("two")) + "\a"
	if !strings.HasSuffix(osc.String(), wantTwo) {
		t.Fatalf("OSC 52 = %q, want suffix %q", osc.String(), wantTwo)
	}
}

func TestWorkerExitDoesNotDropSubsequentWrite(t *testing.T) {
	var (
		hasHelper atomic.Bool
		mu        sync.Mutex
		published string
	)
	s := &store{
		oscEnabled: true,
		storeState: storeState{
			useSystem: true,
			cfg: storeConfig{
				now:         time.Now,
				timeout:     time.Second,
				backoffBase: clipboardBackoffBase,
				backoffMax:  clipboardBackoffMax,
				findCopy: func() (string, []string) {
					if hasHelper.Load() {
						return "custom", nil
					}
					return "", nil
				},
				findPaste: func() (string, []string) { return "", nil },
				runCopy: func(_ context.Context, _ string, _ []string, text string) error {
					mu.Lock()
					published = text
					mu.Unlock()
					return nil
				},
			},
		},
	}

	for i := range 200 {
		hasHelper.Store(true)
		s.set("one")
		hasHelper.Store(false)
		s.set("two")
		hasHelper.Store(true)
		want := fmt.Sprintf("three-%d", i)
		done := s.set(want)
		<-done
		mu.Lock()
		got := published
		mu.Unlock()
		if got != want {
			t.Fatalf("iteration %d: published = %q, want %q", i, got, want)
		}
	}
}

func TestSetSyncWaitsForBoundedPublication(t *testing.T) {
	var external atomic.Value
	external.Store("previous")
	restore := SetSystemBackend(&SystemBackend{
		Timeout: time.Second,
		Write: func(ctx context.Context, text string) error {
			select {
			case <-time.After(40 * time.Millisecond):
				external.Store(text)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer restore()

	SetSync("updated")
	if got := external.Load().(string); got != "updated" {
		t.Fatalf("external = %q after SetSync, want %q", got, "updated")
	}
}

func TestGetReturnsLocalContentWhileWriteIsPending(t *testing.T) {
	writeStarted := make(chan struct{})
	releaseWrite := make(chan struct{})
	var reads atomic.Int32

	restore := SetSystemBackend(&SystemBackend{
		Timeout: time.Second,
		Write: func(ctx context.Context, text string) error {
			close(writeStarted)
			select {
			case <-releaseWrite:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		Read: func(ctx context.Context) (string, bool, error) {
			reads.Add(1)
			return "external", true, nil
		},
	})
	defer restore()

	Set("cut-text")
	<-writeStarted
	if got := Get(); got != "cut-text" || reads.Load() != 0 {
		t.Fatalf("Get() = %q (reads=%d), want local cut-text with 0 system reads", got, reads.Load())
	}

	close(releaseWrite)
	<-WriteDone()
	if got := Get(); got != "external" {
		t.Fatalf("Get() after write = %q, want %q", got, "external")
	}
}

func TestGetTimeoutArmsExponentialBackoffAndResetsOnHealthyRead(t *testing.T) {
	var nowMu sync.Mutex
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	var healthy atomic.Bool
	var attempts atomic.Int32
	restore := SetSystemBackend(&SystemBackend{
		Timeout:     30 * time.Millisecond,
		BackoffBase: 5 * time.Second,
		BackoffMax:  30 * time.Second,
		Now: func() time.Time {
			nowMu.Lock()
			defer nowMu.Unlock()
			return now
		},
		Read: func(ctx context.Context) (string, bool, error) {
			attempts.Add(1)
			if healthy.Load() {
				return "from-system", true, nil
			}
			<-ctx.Done()
			return "", false, ctx.Err()
		},
	})
	defer restore()

	Set("local")
	if got := Get(); got != "local" || attempts.Load() != 1 { // arms 5s
		t.Fatalf("first timeout: got=%q attempts=%d", got, attempts.Load())
	}
	advance(4 * time.Second)
	if got := Get(); got != "local" || attempts.Load() != 1 {
		t.Fatalf("during 5s backoff: got=%q attempts=%d", got, attempts.Load())
	}
	advance(2 * time.Second)
	_ = Get() // arms 10s
	advance(9 * time.Second)
	_ = Get()
	if attempts.Load() != 2 {
		t.Fatalf("during 10s backoff: attempts=%d, want 2", attempts.Load())
	}
	advance(2 * time.Second)
	healthy.Store(true)
	if got := Get(); got != "from-system" || attempts.Load() != 3 { // resets backoff
		t.Fatalf("recovery: got=%q attempts=%d", got, attempts.Load())
	}
	healthy.Store(false)
	_ = Get() // back to 5s, not 20s
	advance(6 * time.Second)
	healthy.Store(true)
	if got := Get(); got != "from-system" || attempts.Load() != 5 {
		t.Fatalf("after reset 5s backoff: got=%q attempts=%d", got, attempts.Load())
	}

	// Large base durations must cap cleanly at maxWait without signed-shift overflow.
	var overflow helperBackoff
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	overflow.record(t0, time.Duration(1<<62), 30*time.Second)
	overflow.record(t0, time.Duration(1<<62), 30*time.Second)
	if !overflow.until.Equal(t0.Add(30 * time.Second)) {
		t.Fatalf("overflow backoff until = %v, want %v", overflow.until, t0.Add(30*time.Second))
	}
}

func TestShutdownGraceAndOSC52Lifecycle(t *testing.T) {
	t.Run("healthy write and OSC 52 teardown", func(t *testing.T) {
		var published atomic.Bool
		restore := SetSystemBackend(&SystemBackend{
			Timeout: time.Second,
			Write: func(ctx context.Context, text string) error {
				select {
				case <-time.After(30 * time.Millisecond):
					published.Store(true)
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		})
		t.Cleanup(restore)

		var buf bytes.Buffer
		SetOSCWriter(&buf)
		Set("hello")
		want := "\033]52;c;" + base64.StdEncoding.EncodeToString([]byte("hello")) + "\a"
		if buf.String() != want {
			t.Fatalf("OSC 52 = %q, want %q", buf.String(), want)
		}
		SetOSCWriter(nil)
		Shutdown(500 * time.Millisecond)
		if !published.Load() {
			t.Fatal("Shutdown did not wait for healthy write within grace")
		}
		Set("after-shutdown")
		if buf.String() != want {
			t.Fatalf("OSC 52 wrote after SetOSCWriter(nil): %q", buf.String())
		}
	})

	t.Run("stalled write canceled at grace", func(t *testing.T) {
		started := make(chan struct{})
		restore := SetSystemBackend(&SystemBackend{
			Timeout: 5 * time.Second,
			Write: func(ctx context.Context, text string) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
		})
		t.Cleanup(restore)

		Set("stuck")
		<-started
		start := time.Now()
		Shutdown(40 * time.Millisecond)
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("Shutdown blocked %s past grace", elapsed)
		}
	})
}

func TestConcurrentSetGetShutdown(t *testing.T) {
	restore := SetSystemBackend(&SystemBackend{
		Timeout: 25 * time.Millisecond,
		Write: func(ctx context.Context, text string) error {
			select {
			case <-time.After(5 * time.Millisecond):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		Read: func(ctx context.Context) (string, bool, error) {
			select {
			case <-time.After(5 * time.Millisecond):
				return "ext", true, nil
			case <-ctx.Done():
				return "", false, ctx.Err()
			}
		},
	})
	defer restore()

	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			payload := strings.Repeat("x", id+1)
			for range 15 {
				Set(payload)
				_ = Get()
				_ = Seq()
				_ = WriteDone()
			}
		}(i)
	}
	wg.Wait()
	Shutdown(100 * time.Millisecond)
}

func TestDrainWaitsForReadStateFinalizationBeforeBackendReplacement(t *testing.T) {
	t.Run("timeout updates backoff before signaling read done", func(t *testing.T) {
		var (
			mu                  sync.Mutex
			trackedDone         chan struct{}
			nowCalls            int
			closedBeforeBackoff bool
		)
		var s *store
		s = &store{
			oscEnabled: true,
			storeState: storeState{
				useSystem: true,
				cfg: storeConfig{
					timeout:     20 * time.Millisecond,
					backoffBase: time.Hour,
					backoffMax:  time.Hour,
					now: func() time.Time {
						mu.Lock()
						defer mu.Unlock()
						nowCalls++
						if nowCalls == 2 && trackedDone != nil {
							select {
							case <-trackedDone:
								closedBeforeBackoff = true
							default:
							}
						}
						return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
					},
					findCopy:  func() (string, []string) { return "", nil },
					findPaste: func() (string, []string) { return "custom", nil },
					runPaste: func(ctx context.Context, _ string, _ []string) (string, bool, error) {
						s.mu.Lock()
						for r := range s.activeReads {
							mu.Lock()
							trackedDone = r.done
							mu.Unlock()
						}
						s.mu.Unlock()
						<-ctx.Done()
						return "", false, ctx.Err()
					},
				},
			},
		}

		_ = s.get()
		mu.Lock()
		defer mu.Unlock()
		if nowCalls < 2 {
			t.Fatalf("nowCalls = %d, want >= 2 (entry + backoff record)", nowCalls)
		}
		if closedBeforeBackoff {
			t.Fatal("read done channel closed before paste backoff state was finalized")
		}
	})

	t.Run("success records lastReadDoneID before drain unblocks", func(t *testing.T) {
		readStarted := make(chan struct{})
		releaseRead := make(chan struct{})
		s := &store{
			oscEnabled: true,
			storeState: storeState{
				useSystem: true,
				cfg: storeConfig{
					now:         time.Now,
					timeout:     time.Second,
					backoffBase: time.Hour,
					backoffMax:  time.Hour,
					findCopy:    func() (string, []string) { return "", nil },
					findPaste:   func() (string, []string) { return "custom", nil },
					runPaste: func(_ context.Context, _ string, _ []string) (string, bool, error) {
						close(readStarted)
						<-releaseRead
						return "old", true, nil
					},
				},
			},
		}

		getDone := make(chan string, 1)
		go func() { getDone <- s.get() }()
		<-readStarted

		s.mu.Lock()
		var rDone chan struct{}
		for r := range s.activeReads {
			rDone = r.done
		}
		s.mu.Unlock()

		close(releaseRead)
		<-rDone

		// Read without s.mu so r.done itself must establish happens-before under -race.
		if s.lastReadDoneID != 1 {
			t.Fatalf("lastReadDoneID = %d when r.done closed, want 1", s.lastReadDoneID)
		}
		<-getDone
	})

	t.Run("backend replacement drain waits for canceled read callback to return", func(t *testing.T) {
		readStarted := make(chan struct{})
		readCanceled := make(chan struct{})
		releaseRead := make(chan struct{})
		s := &store{
			oscEnabled: true,
			storeState: storeState{
				useSystem: true,
				cfg:       defaultStoreConfig(),
			},
		}
		restore1 := s.setSystemBackend(&SystemBackend{
			Timeout: time.Second,
			Read: func(ctx context.Context) (string, bool, error) {
				close(readStarted)
				<-ctx.Done()
				close(readCanceled)
				<-releaseRead
				return "", false, ctx.Err()
			},
		})
		t.Cleanup(restore1)

		getDone := make(chan string, 1)
		go func() { getDone <- s.get() }()
		<-readStarted

		replaced := make(chan func(), 1)
		go func() {
			replaced <- s.setSystemBackend(&SystemBackend{
				Timeout: time.Second,
				Read:    func(context.Context) (string, bool, error) { return "new", true, nil },
			})
		}()

		<-readCanceled
		select {
		case restore2 := <-replaced:
			restore2()
			t.Fatal("setSystemBackend returned before in-flight read finished")
		case <-time.After(40 * time.Millisecond):
		}

		close(releaseRead)
		select {
		case restore2 := <-replaced:
			t.Cleanup(restore2)
		case <-time.After(time.Second):
			t.Fatal("setSystemBackend did not finish after read returned")
		}
		<-getDone
		if got := s.get(); got != "new" {
			t.Fatalf("s.get() after replacement = %q, want %q", got, "new")
		}
	})
}
