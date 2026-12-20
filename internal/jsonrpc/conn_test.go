package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func pipeConn(t *testing.T, opts Options) (*Conn, *Codec) {
	t.Helper()
	connR, peerW := io.Pipe()
	peerR, connW := io.Pipe()
	t.Cleanup(func() {
		_ = peerW.Close()
		_ = connW.Close()
	})
	return NewConn(connR, connW, opts), NewCodec(peerR, peerW)
}

func receive(t *testing.T, codec *Codec) Message {
	t.Helper()
	ch := make(chan Message, 1)
	go func() {
		msg, err := codec.Receive()
		if err == nil {
			ch <- msg
		}
	}()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("no message from conn")
		return Message{}
	}
}

func TestConnAnswersPeerRequest(t *testing.T) {
	_, peer := pipeConn(t, Options{
		OnRequest: func(method string, params json.RawMessage) (any, error) {
			if method == "fail" {
				return nil, errors.New("boom")
			}
			if method == "custom" {
				return nil, &Error{Code: 42, Message: "custom"}
			}
			var n []int
			_ = json.Unmarshal(params, &n)
			return n[0] + n[1], nil
		},
	})

	requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "id": "a", "method": "add", "params": []int{2, 3}}))
	if reply := receive(t, peer); string(reply.ID) != `"a"` || string(reply.Result) != "5" {
		t.Fatalf("add reply = id %s result %s", reply.ID, reply.Result)
	}
	requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "fail"}))
	if reply := receive(t, peer); reply.Error == nil || reply.Error.Code != CodeInternalError || reply.Error.Message != "boom" {
		t.Fatalf("fail reply error = %+v", reply.Error)
	}
	requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "id": 8, "method": "custom"}))
	if reply := receive(t, peer); reply.Error == nil || reply.Error.Code != 42 {
		t.Fatalf("custom reply error = %+v", reply.Error)
	}
}

func TestConnWithoutRequestHandlerRepliesMethodNotFound(t *testing.T) {
	_, peer := pipeConn(t, Options{})
	requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "anything"}))
	if reply := receive(t, peer); reply.Error == nil || reply.Error.Code != CodeMethodNotFound {
		t.Fatalf("reply error = %+v", reply.Error)
	}
}

func TestConnNullResultIsSent(t *testing.T) {
	_, peer := pipeConn(t, Options{
		OnRequest: func(string, json.RawMessage) (any, error) { return nil, nil },
	})
	requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "noop"}))
	if reply := receive(t, peer); string(reply.Result) != "null" || reply.Error != nil {
		t.Fatalf("reply = result %q error %+v", reply.Result, reply.Error)
	}
}

func TestConnDispatchPreservesWireOrderWhileRepliesAreBlocked(t *testing.T) {
	events := make(chan string, 6)
	_, peer := pipeConn(t, Options{
		DispatchRequest: func(request Message, reply func(any, error)) {
			method := request.Method
			events <- method
			if method == "fail" {
				reply(nil, &Error{Code: 42, Message: "custom"})
			} else {
				reply(method, nil)
			}
		},
		OnRequest: func(string, json.RawMessage) (any, error) {
			t.Error("ordered dispatcher did not replace OnRequest")
			return nil, nil
		},
		OnNotification: func(method string, _ json.RawMessage) { events <- method },
	})
	methods := []string{"first", "note-a", "fail", "note-b", "last", "note-c"}
	sent := make(chan error, 1)
	go func() {
		for i, method := range methods {
			message := map[string]any{"jsonrpc": "2.0", "method": method}
			if i%2 == 0 {
				message["id"] = method
			}
			if err := peer.Send(message); err != nil {
				sent <- err
				return
			}
		}
		sent <- nil
	}()
	for _, want := range methods {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("dispatch = %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("unread replies blocked dispatch of later peer messages")
		}
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for range 3 {
		reply := receive(t, peer)
		id := string(reply.ID)
		if seen[id] {
			t.Fatalf("duplicate reply for %s", id)
		}
		seen[id] = true
		if id == `"fail"` {
			if reply.Error == nil || reply.Error.Code != 42 {
				t.Fatalf("custom reply error = %+v", reply.Error)
			}
		} else if (id != `"first"` && id != `"last"`) || string(reply.Result) != id || reply.Error != nil {
			t.Fatalf("reply ID/result mismatch: %+v", reply)
		}
	}
}

func TestConnDeliversNotificationsInOrder(t *testing.T) {
	got := make(chan string, 3)
	_, peer := pipeConn(t, Options{
		OnNotification: func(method string, _ json.RawMessage) { got <- method },
	})
	for _, m := range []string{"a", "b", "c"} {
		requireNoError(t, peer.Send(map[string]any{"jsonrpc": "2.0", "method": m}))
	}
	for _, want := range []string{"a", "b", "c"} {
		select {
		case m := <-got:
			if m != want {
				t.Fatalf("notification = %q, want %q", m, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("notification not delivered")
		}
	}
}

func TestConnCallCancellationForgetsPendingAndReportsID(t *testing.T) {
	cancelled := make(chan int, 1)
	conn, peer := pipeConn(t, Options{OnCancel: func(id int) { cancelled <- id }})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Call(ctx, "slow", nil)
		errc <- err
	}()
	req := receive(t, peer)
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("call error = %v", err)
	}
	if id := <-cancelled; string(req.ID) != "1" || id != 1 {
		t.Fatalf("cancelled id = %d, request id = %s", id, req.ID)
	}
	conn.mu.Lock()
	pending := len(conn.pending)
	conn.mu.Unlock()
	if pending != 0 {
		t.Fatalf("cancelled call left %d pending", pending)
	}
}

func TestConnCloseReleasesCallsBeforeOnClose(t *testing.T) {
	connR, peerW := io.Pipe()
	sent := make(chan struct{}, 4)
	connW := writerFunc(func(p []byte) (int, error) {
		sent <- struct{}{}
		return len(p), nil
	})
	released := make(chan error, 1)
	closed := make(chan error, 1)
	conn := NewConn(connR, connW, Options{OnClose: func(err error) {
		closed <- <-released
	}})
	go func() {
		_, err := conn.Call(context.Background(), "never", nil)
		released <- err
	}()
	<-sent
	requireNoError(t, peerW.Close())
	select {
	case err := <-closed:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("pending call error = %v, want ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnClose never ran")
	}
	<-conn.Done()
	if _, err := conn.Call(context.Background(), "after", nil); err == nil {
		t.Fatal("call after close succeeded")
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func frame(body string) string {
	return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

func TestConnSkipsUndecodableMessages(t *testing.T) {
	bad := frame("{")
	good := func(method string) string { return frame(`{"jsonrpc":"2.0","method":"` + method + `"}`) }
	for _, tc := range []struct {
		name      string
		maxBad    int
		input     string
		delivered []string
		skipped   int
		closeErr  string
	}{
		{name: "bad message then a good one", maxBad: 10, input: bad + frame("[]") + frame(`{"error":"a string"}`) + good("a"), delivered: []string{"a"}, skipped: 3, closeErr: "eof"},
		{name: "eleventh bad message in a row closes", maxBad: 10, input: strings.Repeat(bad, 11) + good("a"), skipped: 10, closeErr: "decode"},
		{name: "good message resets the count", maxBad: 10, input: strings.Repeat(bad, 10) + good("a") + strings.Repeat(bad, 10) + good("b"), delivered: []string{"a", "b"}, skipped: 20, closeErr: "eof"},
		{name: "zero limit closes on the first", maxBad: 0, input: bad + good("a"), closeErr: "decode"},
		{name: "bad Content-Length closes", maxBad: 10, input: "Content-Length: x\r\n\r\n{}" + good("a"), closeErr: "framing"},
		{name: "missing Content-Length closes", maxBad: 10, input: "X: 1\r\n\r\n" + good("a"), closeErr: "framing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var delivered []string
			skipped := 0
			var closeErr error
			conn := NewConn(strings.NewReader(tc.input), io.Discard, Options{
				MaxBadMessages: tc.maxBad,
				OnBadMessage:   func(error) { skipped++ },
				OnNotification: func(method string, _ json.RawMessage) { delivered = append(delivered, method) },
				OnClose:        func(err error) { closeErr = err },
			})
			<-conn.Done()
			if !slices.Equal(delivered, tc.delivered) || skipped != tc.skipped {
				t.Fatalf("delivered %v and skipped %d, want %v and %d", delivered, skipped, tc.delivered, tc.skipped)
			}
			var decodeErr *DecodeError
			got := "framing"
			if errors.Is(closeErr, io.EOF) {
				got = "eof"
			} else if errors.As(closeErr, &decodeErr) {
				got = "decode"
			}
			if got != tc.closeErr {
				t.Fatalf("closed with %v, want a %s error", closeErr, tc.closeErr)
			}
		})
	}
}
