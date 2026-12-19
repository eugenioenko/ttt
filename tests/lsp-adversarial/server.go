package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type server struct {
	in      *bufio.Reader
	outMu   sync.Mutex
	out     io.Writer
	traceMu sync.Mutex
	trace   *os.File
	sc      *scenario

	mu      sync.Mutex
	counts  map[string]int
	docURI  string
	docText string
	rootURI string
	nextID  int

	outside string
	work    string
}

func serve(name, tracePath string) error {
	sc := findScenario(name)
	if sc == nil {
		return fmt.Errorf("unknown scenario %q", name)
	}
	trace, err := os.Create(tracePath)
	if err != nil {
		return err
	}
	s := &server{
		in:      bufio.NewReaderSize(os.Stdin, 1<<16),
		out:     os.Stdout,
		trace:   trace,
		sc:      sc,
		counts:  map[string]int{},
		outside: os.Getenv("ADV_OUTSIDE"),
		work:    os.Getenv("ADV_WORK"),
	}
	if sc.Start != nil {
		sc.Start(s)
	}
	for {
		msg, err := s.read()
		if err != nil {
			s.record("eof", err.Error())
			if sc.KeepAlive {
				time.Sleep(time.Hour)
			}
			return nil
		}
		s.handle(msg)
	}
}

func (s *server) record(direction string, v any) {
	s.traceMu.Lock()
	defer s.traceMu.Unlock()
	line, _ := json.Marshal(map[string]any{"t": time.Now().UnixMilli(), "dir": direction, "msg": v})
	if len(line) > 4096 {
		line = append(line[:4096:4096], []byte("...")...)
	}
	_, _ = s.trace.Write(append(line, '\n'))
}

func (s *server) read() (message, error) {
	length := -1
	for {
		line, err := s.in.ReadString('\n')
		if err != nil {
			return message{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if name, val, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "Content-Length") {
			length, _ = strconv.Atoi(strings.TrimSpace(val))
		}
	}
	if length < 0 {
		return message{}, fmt.Errorf("missing Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(s.in, body); err != nil {
		return message{}, err
	}
	var msg message
	if err := json.Unmarshal(body, &msg); err != nil {
		return message{}, err
	}
	s.record("in", json.RawMessage(body))
	return msg, nil
}

func (s *server) raw(b []byte) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	s.record("raw", fmt.Sprintf("%d bytes: %.200q", len(b), b))
	_, _ = s.out.Write(b)
}

func frame(body []byte) []byte {
	return append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))), body...)
}

func (s *server) send(v any) {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	s.sendBody(body)
}

func (s *server) sendBody(body []byte) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	s.record("out", json.RawMessage(truncateJSON(body)))
	_, _ = s.out.Write(frame(body))
}

func truncateJSON(body []byte) []byte {
	if len(body) <= 2048 && json.Valid(body) {
		return body
	}
	q, _ := json.Marshal(fmt.Sprintf("%d bytes: %.300s", len(body), body))
	return q
}

func (s *server) reply(id json.RawMessage, result any) {
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *server) replyRaw(id json.RawMessage, result string) {
	s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result)))
}

func (s *server) replyError(id json.RawMessage, code int, msg string) {
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
}

func (s *server) notify(method string, params any) {
	s.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (s *server) request(method string, params any) {
	s.mu.Lock()
	s.nextID++
	id := fmt.Sprintf("adv-%d", s.nextID)
	s.mu.Unlock()
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
}

func (s *server) uri() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docURI
}

func (s *server) workURI(name string) string {
	return "file://" + s.work + "/" + name
}

func (s *server) outsideURI(name string) string {
	return "file://" + s.outside + "/" + name
}

func (s *server) handle(msg message) {
	s.mu.Lock()
	s.counts[msg.Method]++
	n := s.counts[msg.Method]
	switch msg.Method {
	case "initialize":
		var p struct {
			RootURI string `json:"rootUri"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		s.rootURI = p.RootURI
	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"textDocument"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if strings.HasSuffix(p.TextDocument.URI, "/main.js") {
			s.docURI = p.TextDocument.URI
			s.docText = p.TextDocument.Text
		}
	case "textDocument/didChange":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if p.TextDocument.URI == s.docURI && len(p.ContentChanges) > 0 {
			s.docText = p.ContentChanges[len(p.ContentChanges)-1].Text
		}
	}
	s.mu.Unlock()

	if len(msg.Method) == 0 {
		return
	}
	if s.sc.Handle != nil && s.sc.Handle(s, msg, n) {
		return
	}
	s.defaultHandle(msg, n)
}

func pos(line, char int) map[string]int { return map[string]int{"line": line, "character": char} }

func rng(l1, c1, l2, c2 int) map[string]any {
	return map[string]any{"start": pos(l1, c1), "end": pos(l2, c2)}
}

func diag(line, char int, msg string) map[string]any {
	return map[string]any{"range": rng(line, char, line, char+1), "severity": 2, "source": "adv", "message": msg}
}

func (s *server) capabilities() map[string]any {
	caps := map[string]any{
		"textDocumentSync":           1,
		"hoverProvider":              true,
		"definitionProvider":         true,
		"implementationProvider":     true,
		"typeDefinitionProvider":     true,
		"referencesProvider":         true,
		"documentSymbolProvider":     true,
		"renameProvider":             true,
		"documentFormattingProvider": true,
		"codeActionProvider":         true,
		"completionProvider":         map[string]any{"triggerCharacters": []string{"."}, "resolveProvider": true},
		"signatureHelpProvider":      map[string]any{"triggerCharacters": []string{"("}, "retriggerCharacters": []string{","}},
		"inlayHintProvider":          map[string]any{"resolveProvider": true},
	}
	if s.sc.Caps != nil {
		s.sc.Caps(caps)
	}
	return caps
}

func (s *server) defaultHandle(msg message, n int) {
	id := msg.ID
	switch msg.Method {
	case "initialize":
		s.reply(id, map[string]any{"capabilities": s.capabilities(), "serverInfo": map[string]any{"name": "adv-lsp"}})
	case "initialized":
		if s.sc.AfterInit != nil {
			go s.sc.AfterInit(s)
		}
	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if strings.HasSuffix(p.TextDocument.URI, "/main.js") {
			s.notify("textDocument/publishDiagnostics", map[string]any{
				"uri":         p.TextDocument.URI,
				"diagnostics": []any{diag(0, 0, "ADV_READY")},
			})
			if s.sc.AfterOpen != nil {
				go s.sc.AfterOpen(s)
			}
		}
	case "textDocument/hover":
		s.reply(id, map[string]any{"contents": map[string]any{"kind": "markdown", "value": "ADV_HOVER_OK"}})
	case "textDocument/completion":
		s.reply(id, map[string]any{"isIncomplete": false, "items": []any{map[string]any{"label": "advCompletion", "kind": 6}}})
	case "completionItem/resolve":
		s.replyRaw(id, string(msg.Params))
	case "textDocument/signatureHelp":
		s.reply(id, map[string]any{
			"signatures":      []any{map[string]any{"label": "advSig(a, b)", "parameters": []any{map[string]any{"label": "a"}, map[string]any{"label": "b"}}}},
			"activeSignature": 0, "activeParameter": 0,
		})
	case "textDocument/definition", "textDocument/implementation", "textDocument/typeDefinition":
		s.reply(id, []any{map[string]any{"uri": s.workURI("other.js"), "range": rng(0, 0, 0, 0)}})
	case "textDocument/references":
		s.reply(id, []any{map[string]any{"uri": s.uri(), "range": rng(1, 6, 1, 11)}})
	case "textDocument/documentSymbol":
		s.reply(id, []any{map[string]any{"name": "advSymbol", "kind": 13, "range": rng(1, 0, 1, 10), "selectionRange": rng(1, 6, 1, 11)}})
	case "textDocument/rename":
		var p struct {
			NewName string `json:"newName"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		s.reply(id, map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(1, 6, 1, 11), "newText": p.NewName}}}})
	case "textDocument/formatting", "textDocument/rangeFormatting":
		s.reply(id, []any{})
	case "textDocument/codeAction":
		s.reply(id, []any{map[string]any{"title": "ADV_ACTION", "kind": "quickfix", "edit": map[string]any{"changes": map[string]any{}}}})
	case "codeAction/resolve", "inlayHint/resolve":
		s.replyRaw(id, string(msg.Params))
	case "textDocument/inlayHint":
		s.reply(id, []any{})
	case "workspace/executeCommand":
		s.reply(id, nil)
	case "shutdown":
		s.reply(id, nil)
	case "exit":
		os.Exit(0)
	default:
		if len(id) > 0 {
			s.replyError(id, -32601, "unsupported "+msg.Method)
		}
	}
}
