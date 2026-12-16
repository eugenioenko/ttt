package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

func TestInitializationTimeoutOverride(t *testing.T) {
	previous, previousInit := requestTimeout, defaultInitializationTimeout
	requestTimeout, defaultInitializationTimeout = 30*time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { requestTimeout, defaultInitializationTimeout = previous, previousInit })
	for _, tc := range []struct {
		name     string
		timeout  time.Duration
		method   string
		succeeds bool
	}{
		{"default", 0, "initialize", false},
		{"extended", time.Second, "initialize", true},
		{"ordinary request", time.Second, "textDocument/hover", false},
		{"negative", -time.Second, "initialize", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, server := pipeClient(t)
			c.initializationTimeout = tc.timeout
			go func() {
				req, err := server.Receive()
				if err != nil {
					return
				}
				time.Sleep(100 * time.Millisecond)
				_ = server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{}`)})
			}()
			_, err := c.callContext(context.Background(), tc.method, nil)
			if tc.succeeds {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "timed out") {
				t.Fatalf("expected request timeout, got %v", err)
			}
		})
	}
}

func TestInitializationTimeoutHonorsCancellation(t *testing.T) {
	c, server := pipeClient(t)
	c.initializationTimeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = server.Receive(); cancel() }()
	if _, err := c.callContext(ctx, "initialize", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestManagerConfiguresInitializationTimeout(t *testing.T) {
	for _, ms := range []int{0, -1, 60000} {
		m := fakeServerManager(t, "ok")
		cfg := m.config.Servers["fake"]
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"initializationTimeout":%d}`, ms)), &cfg); err != nil {
			t.Fatal(err)
		}
		m.config.Servers["fake"] = cfg
		t.Cleanup(m.Shutdown)
		c, err := m.ClientForLanguage("fake", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		want := time.Duration(0)
		if ms > 0 {
			want = time.Duration(ms) * time.Millisecond
		}
		if c.initializationTimeout != want {
			t.Errorf("timeout = %v, want %v", c.initializationTimeout, want)
		}
	}
}
