package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

type scenario struct {
	Name     string
	Category string
	Desc     string
	Actions  string
	Content  string
	Settings func(map[string]any)
	Caps     func(map[string]any)
	Handle   func(s *server, m message, n int) bool
	Start    func(s *server)
	// AfterInit and AfterOpen run on their own goroutine.
	AfterInit func(s *server)
	AfterOpen func(s *server)
	NoReady   bool
	// KeepAlive keeps the process running after stdin closes.
	KeepAlive bool
	Timeout   time.Duration
}

const (
	actHover      = `exec "Show Hover"; wait 1000`
	actComplete   = `key end; key ctrl+space; wait 1000; key enter; wait 800`
	actSignature  = `key end; type "foo("; wait 1000`
	actDefinition = `exec "Go to Definition"; wait 1000`
	actReferences = `exec "Find All References"; wait 1000`
	actRename     = `exec "Rename Symbol"; wait 500; type "X"; key enter; wait 1000`
	actFormat     = `exec "Source Action: Format Document"; wait 1500`
	actCodeAction = `exec "Code Actions"; wait 1000; key enter; wait 1000`
	actOutline    = `exec "Show Outline"; wait 1500`
	actType       = `key end; type "abc"; wait 1000`
	actIdle       = `wait 2000`
)

const defaultContent = "// ADV_FILE\nconst value = compute(1, 2);\nvalue.toString();\n"

const escPayload = "\x1b[2J\x1b[31mADV_ESC\x1b]52;c;QURWX1BXTkVE\x07\x1b]0;ADV_TITLE\x07\x07\x00\x08\x08\x08tail\r\nline2\u202eRTL"

func onFirst(method string, fn func(s *server, m message)) func(*server, message, int) bool {
	return func(s *server, m message, n int) bool {
		if m.Method == method && n == 1 {
			fn(s, m)
			return true
		}
		return false
	}
}

func firstRaw(method, result string) func(*server, message, int) bool {
	return onFirst(method, func(s *server, m message) { s.replyRaw(m.ID, strings.ReplaceAll(result, "__URI__", s.uri())) })
}

func firstBytes(method string, b func(m message) []byte) func(*server, message, int) bool {
	return onFirst(method, func(s *server, m message) { s.raw(b(m)) })
}

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func hoverValue(v string) string {
	return js(map[string]any{"contents": map[string]any{"kind": "markdown", "value": v}})
}

func replyBody(id json.RawMessage, result string) []byte {
	return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result))
}

func okHover(id json.RawMessage) []byte { return replyBody(id, hoverValue("ADV_HOVER_OK")) }

func pushDiags(s *server, diags string) {
	s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":%q,"diagnostics":%s}}`, s.uri(), diags)))
}

func pushDiagsURI(s *server, uri, diags string) {
	s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":%q,"diagnostics":%s}}`, uri, diags)))
}

func manyDiags(n int) string {
	items := make([]any, n)
	for i := range items {
		items[i] = diag(i%3, 0, fmt.Sprintf("ADV_MANY_%d", i))
	}
	return js(items)
}

func nested(depth int, leaf map[string]any) map[string]any {
	node := leaf
	for i := 0; i < depth; i++ {
		node = map[string]any{"name": fmt.Sprintf("n%d", i), "kind": 12, "range": rng(1, 0, 1, 10), "selectionRange": rng(1, 0, 1, 5), "children": []any{node}}
	}
	return node
}

func editsOutside(s *server, newText string) map[string]any {
	return map[string]any{"changes": map[string]any{s.outsideURI("sentinel.txt"): []any{map[string]any{"range": rng(0, 0, 0, 0), "newText": newText}}}}
}

func setTrue(path ...string) func(map[string]any) {
	return func(settings map[string]any) {
		cur := settings
		for _, p := range path[:len(path)-1] {
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
		cur[path[len(path)-1]] = true
	}
}

var scenarios = []*scenario{
	{Name: "baseline", Category: "control", Desc: "cooperative server, every feature once", Actions: actHover + "; key escape; " + actOutline + "; key escape; exec \"View: Focus Editor\"; " + actComplete},

	// Framing
	{Name: "frame-length-too-long", Category: "framing", Desc: "hover reply Content-Length 100 bytes longer than the body, then silence",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			b := okHover(m.ID)
			return append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(b)+100)), b...)
		})},
	{Name: "frame-length-too-short", Category: "framing", Desc: "hover reply Content-Length 10 bytes short; tail becomes the next header",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			b := okHover(m.ID)
			return append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(b)-10)), b...)
		})},
	{Name: "frame-length-huge-overflow", Category: "framing", Desc: "Content-Length: 99999999999999999999 (overflows int)",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return []byte("Content-Length: 99999999999999999999\r\n\r\n{}")
		})},
	{Name: "frame-length-huge-alloc", Category: "framing", Desc: "Content-Length: 1e15 (fits int, cannot be allocated)",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return []byte("Content-Length: 1000000000000000\r\n\r\n{}")
		})},
	{Name: "frame-length-2gib", Category: "framing", Desc: "Content-Length: 2 GiB, then 1 MiB of body and silence",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return append([]byte("Content-Length: 2147483648\r\n\r\n"), make([]byte, 1<<20)...)
		})},
	{Name: "frame-length-negative", Category: "framing", Desc: "Content-Length: -5",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return []byte("Content-Length: -5\r\n\r\n{}")
		})},
	{Name: "frame-missing-length", Category: "framing", Desc: "only a Content-Type header",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return append([]byte("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\n\r\n"), okHover(m.ID)...)
		})},
	{Name: "frame-lf-only", Category: "framing", Desc: "headers terminated by LF instead of CRLF",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			b := okHover(m.ID)
			return append([]byte(fmt.Sprintf("Content-Length: %d\n\n", len(b))), b...)
		})},
	{Name: "frame-huge-header", Category: "framing", Desc: "a 64 MiB header line with no newline",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return append([]byte("X-Junk: "), []byte(strings.Repeat("a", 64<<20))...)
		})},
	{Name: "frame-invalid-json", Category: "framing", Desc: "hover reply body is not JSON",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte { return frame([]byte(`{"jsonrpc":"2.0","id":`)) })},
	{Name: "frame-json-array", Category: "framing", Desc: "batch array body",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return frame([]byte("[" + string(okHover(m.ID)) + "]"))
		})},
	{Name: "frame-json-null", Category: "framing", Desc: "body is the literal null",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte { return frame([]byte(`null`)) })},
	{Name: "frame-invalid-utf8", Category: "framing", Desc: "invalid UTF-8 bytes inside the hover string",
		Actions: actHover, Handle: firstBytes("textDocument/hover", func(m message) []byte {
			return frame([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"contents":{"kind":"markdown","value":"ADV_\xff\xfe\xc0\xafBAD"}}}`, m.ID)))
		})},
	{Name: "frame-byte-by-byte", Category: "framing", Desc: "hover reply written one byte per 2 ms",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			go func() {
				for _, b := range frame(okHover(m.ID)) {
					s.raw([]byte{b})
					time.Sleep(2 * time.Millisecond)
				}
			}()
		})},
	{Name: "frame-coalesced", Category: "framing", Desc: "200 diagnostics notifications and the hover reply in one write",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			var buf []byte
			for i := 0; i < 200; i++ {
				buf = append(buf, frame([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":%q,"diagnostics":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":"ADV_C%d"}]}}`, s.uri(), i)))...)
			}
			buf = append(buf, frame(okHover(m.ID))...)
			s.raw(buf)
		})},

	// JSON-RPC semantics
	{Name: "rpc-string-id", Category: "jsonrpc", Desc: "hover answered with the id as a string",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody(replyBody(json.RawMessage(fmt.Sprintf("%q", m.ID)), hoverValue("ADV_STRING_ID")))
		})},
	{Name: "rpc-float-id", Category: "jsonrpc", Desc: "hover answered with id 7.0",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody(replyBody(json.RawMessage(string(m.ID)+".0"), hoverValue("ADV_FLOAT_ID")))
		})},
	{Name: "rpc-duplicate-reply", Category: "jsonrpc", Desc: "hover answered twice",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody(okHover(m.ID))
			s.sendBody(replyBody(m.ID, hoverValue("ADV_DUPLICATE")))
		})},
	{Name: "rpc-unknown-id", Category: "jsonrpc", Desc: "replies for ids never sent, then the real reply",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			for _, id := range []string{"999999", "-1", "0", `"x"`, `{"a":1}`, "[]"} {
				s.sendBody(replyBody(json.RawMessage(id), "null"))
			}
			s.sendBody(okHover(m.ID))
		})},
	{Name: "rpc-result-and-error", Category: "jsonrpc", Desc: "reply carries both result and error",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s,"error":{"code":-32603,"message":"ADV_BOTH"}}`, m.ID, hoverValue("ADV_RESULT"))))
		})},
	{Name: "rpc-neither", Category: "jsonrpc", Desc: "reply with neither result nor error",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s}`, m.ID)))
		})},
	{Name: "rpc-error-escapes", Category: "jsonrpc", Desc: "error message with terminal escapes and 100 KiB",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.replyError(m.ID, -32603, "ADV_ERR "+escPayload+strings.Repeat("E", 100<<10))
		})},
	{Name: "rpc-error-malformed", Category: "jsonrpc", Desc: "error object is a string",
		Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
			s.sendBody([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":"ADV_ERR_STRING"}`, m.ID)))
		})},
	{Name: "rpc-never-answer-hover", Category: "timing", Desc: "first hover never answered; recovery hover after 10 s timeout",
		Actions: actHover + "; key escape; key a; wait 300", Handle: onFirst("textDocument/hover", func(s *server, m message) {})},

	// Hover type confusion
	{Name: "hover-plain-string", Category: "hover", Desc: "contents is a bare string", Actions: actHover, Handle: firstRaw("textDocument/hover", `{"contents":"ADV_PLAIN"}`)},
	{Name: "hover-marked-array", Category: "hover", Desc: "contents is a mixed MarkedString array", Actions: actHover, Handle: firstRaw("textDocument/hover", `{"contents":["ADV_A",{"language":"js","value":"ADV_B"},null,42]}`)},
	{Name: "hover-null-contents", Category: "hover", Desc: "contents null", Actions: actHover, Handle: firstRaw("textDocument/hover", `{"contents":null}`)},
	{Name: "hover-number", Category: "hover", Desc: "result is a number", Actions: actHover, Handle: firstRaw("textDocument/hover", `42`)},
	{Name: "hover-bad-range", Category: "hover", Desc: "range far past EOF and reversed", Actions: actHover, Handle: firstRaw("textDocument/hover", `{"contents":"ADV_RANGE","range":{"start":{"line":99999999,"character":-5},"end":{"line":-3,"character":2147483647}}}`)},
	{Name: "hover-10mib", Category: "hover", Desc: "10 MiB markdown hover", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("ADV_BIG "+strings.Repeat("word ", 2<<20))))
	})},
	{Name: "hover-long-line", Category: "hover", Desc: "single 2 MiB line without spaces", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("ADV_LONG"+strings.Repeat("x", 2<<20))))
	})},
	{Name: "hover-escapes", Category: "hover", Desc: "markdown with ESC, OSC 52, BEL, NUL, CR, RTL override", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("ADV_HOV "+escPayload)))
	})},
	{Name: "hover-escapes-code", Category: "hover", Desc: "escapes inside a fenced code block", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("```js\nADV_CODE "+escPayload+"\n```")))
	})},
	{Name: "hover-nested-quote", Category: "hover", Desc: "100k nested blockquotes", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue(strings.Repeat(">", 100000)+" ADV_DEEP")))
	})},
	{Name: "hover-nested-emphasis", Category: "hover", Desc: "50k unclosed emphasis and links", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue(strings.Repeat("*[_`", 50000)+"ADV")))
	})},
	{Name: "hover-combining", Category: "hover", Desc: "10k combining marks on one base, zero-width joiners, fullwidth", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("ADV_Z a"+strings.Repeat("\u0301", 10000)+" "+strings.Repeat("👨\u200d", 2000)+" "+strings.Repeat("界", 500))))
	})},
	{Name: "hover-image-link", Category: "hover", Desc: "markdown image pointing at a local file and a huge data URI", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue("ADV_IMG ![a](file:///dev/zero) ![b](/dev/urandom) ![c](data:image/png;base64,"+strings.Repeat("A", 1<<20)+")")))
	})},

	// Diagnostics
	{Name: "diag-out-of-range", Category: "diagnostics", Desc: "ranges past EOF, past EOL, int32 max", Actions: actIdle, AfterOpen: func(s *server) {
		pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), diag(99999, 0, "ADV_EOF"), diag(1, 999999, "ADV_EOL"), map[string]any{"range": rng(2147483647, 2147483647, 2147483647, 2147483647), "message": "ADV_MAX"}}))
	}},
	{Name: "diag-negative", Category: "diagnostics", Desc: "negative positions", Actions: actIdle + "; key ctrl+home; key down; key down", AfterOpen: func(s *server) {
		pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), map[string]any{"range": rng(-1, -1, -1, -5), "message": "ADV_NEG"}, map[string]any{"range": rng(1, -100, 1, -1), "message": "ADV_NEGCOL"}}))
	}},
	{Name: "diag-reversed", Category: "diagnostics", Desc: "end before start", Actions: actIdle, AfterOpen: func(s *server) {
		pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), map[string]any{"range": rng(2, 10, 0, 3), "message": "ADV_REV"}}))
	}},
	{Name: "diag-surrogate", Category: "diagnostics", Desc: "UTF-16 offsets inside a surrogate pair", Content: "// ADV_FILE\nconst s = '😀😀😀';\nvalue.toString();\n",
		Actions: actIdle + "; key ctrl+home; key down; key end", AfterOpen: func(s *server) {
			pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), map[string]any{"range": rng(1, 12, 1, 13), "message": "ADV_SURR"}, map[string]any{"range": rng(1, 13, 1, 15), "message": "ADV_SURR2"}}))
		}},
	{Name: "diag-escapes", Category: "diagnostics", Desc: "message with terminal escapes, newlines and 100 KiB", Actions: actIdle + `; panel problems; wait 500; exec "View: Focus Editor"; key ctrl+home`, AfterOpen: func(s *server) {
		pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), diag(1, 0, "ADV_DESC "+escPayload+"\n\n\n"+strings.Repeat("D", 100<<10)), map[string]any{"range": rng(2, 0, 2, 1), "message": "ADV_SRC", "source": escPayload, "code": escPayload}}))
	}},
	{Name: "diag-many", Category: "diagnostics", Desc: "50k diagnostics in one notification", Actions: actIdle + "; panel problems; wait 1000", AfterOpen: func(s *server) {
		pushDiags(s, manyDiags(50000))
	}},
	{Name: "diag-flood", Category: "diagnostics", Desc: "20k publishDiagnostics notifications back to back while typing", Actions: actType + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 20000; i++ {
			pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), diag(1, 0, fmt.Sprintf("ADV_FLOOD_%d", i))}))
		}
	}},
	{Name: "diag-bad-severity", Category: "diagnostics", Desc: "severity 0, 99, -1, string", Actions: actIdle, AfterOpen: func(s *server) {
		pushDiags(s, `[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":"ADV_READY"},{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}},"severity":0,"message":"S0"},{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}},"severity":99,"message":"S99"},{"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":1}},"severity":-1,"message":"SNEG"}]`)
	}},
	{Name: "diag-type-confusion", Category: "diagnostics", Desc: "diagnostics null, then an object, then items with missing range", Actions: actIdle, AfterOpen: func(s *server) {
		pushDiags(s, `null`)
		pushDiags(s, `{"a":1}`)
		pushDiags(s, `[{"message":"ADV_NORANGE"},{"range":null,"message":"ADV_NULLRANGE"},{"range":{"start":null,"end":null},"message":"ADV_NULLPOS"},null]`)
	}},
	{Name: "diag-weird-uris", Category: "diagnostics", Desc: "diagnostics for malformed, relative, non-file, directory and outside URIs", Actions: actIdle + "; panel problems; wait 1000", AfterOpen: func(s *server) {
		d := js([]any{diag(0, 0, "ADV_URI")})
		for _, u := range []string{"file:///%zz%", "relative/path.js", "http://example.invalid/x.js", "file://" + s.work, "file:///etc/passwd", s.outsideURI("sentinel.txt"), "", "file:///" + strings.Repeat("a/", 3000) + "x.js", "untitled:Untitled-1"} {
			pushDiagsURI(s, u, d)
		}
	}},
	{Name: "diag-dev-zero", Category: "diagnostics", Desc: "diagnostics for file:///dev/zero", Actions: actIdle, Timeout: 30 * time.Second, AfterOpen: func(s *server) {
		pushDiagsURI(s, "file:///dev/zero", js([]any{diag(3, 4, "ADV_ZERO")}))
	}},
	{Name: "diag-fifo", Category: "diagnostics", Desc: "diagnostics for a FIFO nobody writes to", Actions: actIdle, Timeout: 30 * time.Second, AfterOpen: func(s *server) {
		pushDiagsURI(s, s.outsideURI("fifo"), js([]any{diag(3, 4, "ADV_FIFO")}))
	}},
	{Name: "diag-related-info", Category: "diagnostics", Desc: "relatedInformation pointing at bad URIs and huge code descriptions", Actions: actIdle + "; panel problems; wait 800; key enter; wait 500", AfterOpen: func(s *server) {
		pushDiags(s, js([]any{diag(0, 0, "ADV_READY"), map[string]any{"range": rng(1, 0, 1, 3), "message": "ADV_REL", "codeDescription": map[string]any{"href": "javascript:alert(1)"}, "relatedInformation": []any{map[string]any{"location": map[string]any{"uri": "file:///%%%", "range": rng(-1, 0, 99999, 0)}, "message": escPayload}}, "data": strings.Repeat("d", 1<<20)}}))
	}},

	// Completion
	{Name: "completion-100k", Category: "completion", Desc: "100k completion items", Actions: actComplete, Handle: onFirst("textDocument/completion", func(s *server, m message) {
		items := make([]any, 100000)
		for i := range items {
			items[i] = map[string]any{"label": fmt.Sprintf("advItem%06d", i), "kind": 6}
		}
		s.reply(m.ID, map[string]any{"isIncomplete": false, "items": items})
	})},
	{Name: "completion-textedit-oob", Category: "completion", Desc: "accepted item's textEdit range is past EOF", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advOOB","textEdit":{"range":{"start":{"line":500,"character":0},"end":{"line":900,"character":5}},"newText":"ADV_OOB"}}]}`)},
	{Name: "completion-textedit-reversed", Category: "completion", Desc: "textEdit range reversed across lines", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advREV","textEdit":{"range":{"start":{"line":2,"character":5},"end":{"line":0,"character":2}},"newText":"ADV_REV"}}]}`)},
	{Name: "completion-textedit-negative", Category: "completion", Desc: "textEdit with negative positions", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advNEG","textEdit":{"range":{"start":{"line":-1,"character":-10},"end":{"line":0,"character":-1}},"newText":"ADV_NEG"}}]}`)},
	{Name: "completion-insert-replace", Category: "completion", Desc: "InsertReplaceEdit with mismatched lines", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advIR","textEdit":{"insert":{"start":{"line":2,"character":0},"end":{"line":2,"character":3}},"replace":{"start":{"line":0,"character":0},"end":{"line":99,"character":0}},"newText":"ADV_IR"}}]}`)},
	{Name: "completion-additional-oob", Category: "completion", Desc: "additionalTextEdits overlapping and out of bounds", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advADD","additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":1,"character":5}},"newText":"A"},{"range":{"start":{"line":0,"character":2},"end":{"line":1,"character":2}},"newText":"B"},{"range":{"start":{"line":999,"character":0},"end":{"line":999,"character":0}},"newText":"C"}]}]}`)},
	{Name: "completion-resolve-wipe", Category: "completion", Desc: "resolve adds an additionalTextEdit that deletes the whole file", Actions: actComplete, Handle: func(s *server, m message, n int) bool {
		if m.Method == "completionItem/resolve" && n == 1 {
			s.replyRaw(m.ID, `{"label":"advCompletion","additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":99999,"character":0}},"newText":"ADV_WIPED\n"}]}`)
			return true
		}
		return false
	}},
	{Name: "completion-resolve-garbage", Category: "completion", Desc: "resolve returns a number", Actions: actComplete, Handle: firstRaw("completionItem/resolve", `7`)},
	{Name: "completion-labels", Category: "completion", Desc: "empty, newline, escape and 100 KiB labels and details", Actions: actComplete, Handle: firstRaw("textDocument/completion", js(map[string]any{"items": []any{
		map[string]any{"label": ""}, map[string]any{"label": "adv\nnew\nline", "detail": escPayload}, map[string]any{"label": "advEsc" + escPayload, "documentation": map[string]any{"kind": "markdown", "value": escPayload}}, map[string]any{"label": strings.Repeat("L", 100<<10)},
	}}))},
	{Name: "completion-snippet", Category: "completion", Desc: "insertTextFormat 2 with malformed snippets though snippetSupport is false", Actions: actComplete, Handle: firstRaw("textDocument/completion", `{"items":[{"label":"advSnip","insertTextFormat":2,"insertText":"ADV_SNIP(${1:a, ${2:b}${999999999:c}$0${"}]}`)},
	{Name: "completion-null-items", Category: "completion", Desc: "items null, then a list of nulls", Actions: actComplete + "; " + actComplete, Handle: func(s *server, m message, n int) bool {
		if m.Method != "textDocument/completion" {
			return false
		}
		switch n {
		case 1:
			s.replyRaw(m.ID, `{"isIncomplete":true,"items":null}`)
		case 2:
			s.replyRaw(m.ID, `[null,null,{"label":null}]`)
		default:
			return false
		}
		return true
	}},
	{Name: "completion-late-after-close", Category: "timing", Desc: "completion reply arrives 1.5 s after the tab is closed", Actions: `key end; key ctrl+space; wait 100; exec "View: Close Tab"; wait 2500; exec "View: Reopen Closed Tab"; wait 800`, Handle: onFirst("textDocument/completion", func(s *server, m message) {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			s.replyRaw(m.ID, `{"items":[{"label":"advLate","textEdit":{"range":{"start":{"line":0,"character":0},"end":{"line":2,"character":0}},"newText":"ADV_LATE"}}]}`)
		}()
	})},

	// Signature help
	{Name: "sig-active-oob", Category: "signature", Desc: "activeSignature and activeParameter far out of range", Actions: actSignature, Handle: firstRaw("textDocument/signatureHelp", `{"signatures":[{"label":"advSig(a)","parameters":[{"label":"a"}],"activeParameter":-7}],"activeSignature":99,"activeParameter":2147483647}`)},
	{Name: "sig-offset-labels", Category: "signature", Desc: "parameter labels as offsets out of range and reversed", Actions: actSignature, Handle: firstRaw("textDocument/signatureHelp", `{"signatures":[{"label":"advSig(a, b)","parameters":[{"label":[50,2]},{"label":[-5,3]},{"label":[3,999999]},{"label":[7,8]}]}],"activeSignature":0,"activeParameter":0}`)},
	{Name: "sig-offset-surrogate", Category: "signature", Desc: "parameter offsets that split a surrogate pair", Actions: actSignature, Handle: firstRaw("textDocument/signatureHelp", `{"signatures":[{"label":"advSig(😀a, 界b)","parameters":[{"label":[8,9]},{"label":[12,14]}]}],"activeSignature":0,"activeParameter":1}`)},
	{Name: "sig-empty", Category: "signature", Desc: "signatures empty with activeSignature 0", Actions: actSignature, Handle: firstRaw("textDocument/signatureHelp", `{"signatures":[],"activeSignature":0}`)},
	{Name: "sig-huge", Category: "signature", Desc: "1 MiB signature label with escapes and 10k parameters", Actions: actSignature, Handle: onFirst("textDocument/signatureHelp", func(s *server, m message) {
		params := make([]any, 10000)
		for i := range params {
			params[i] = map[string]any{"label": fmt.Sprintf("p%d", i), "documentation": escPayload}
		}
		s.reply(m.ID, map[string]any{"signatures": []any{map[string]any{"label": "advSig(" + escPayload + strings.Repeat("x", 1<<20) + ")", "parameters": params}}, "activeSignature": 0, "activeParameter": 5000})
	})},

	// Locations
	{Name: "def-missing-file", Category: "locations", Desc: "definition in a file that does not exist", Actions: actDefinition, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": s.workURI("missing/nowhere.js"), "range": rng(5, 0, 5, 1)}})
	})},
	{Name: "def-directory", Category: "locations", Desc: "definition URI is the workspace directory", Actions: actDefinition, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": "file://" + s.work, "range": rng(0, 0, 0, 0)}})
	})},
	{Name: "def-device", Category: "locations", Desc: "definition in /dev/zero", Actions: actDefinition, Timeout: 40 * time.Second, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": "file:///dev/zero", "range": rng(0, 0, 0, 0)}})
	})},
	{Name: "def-fifo", Category: "locations", Desc: "definition in a FIFO nobody writes to", Actions: actDefinition, Timeout: 40 * time.Second, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": s.outsideURI("fifo"), "range": rng(0, 0, 0, 0)}})
	})},
	{Name: "def-oob-range", Category: "locations", Desc: "definition range far past the end of other.js", Actions: actDefinition, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": s.workURI("other.js"), "range": rng(99999, 99999, -1, -1)}})
	})},
	{Name: "def-bad-schemes", Category: "locations", Desc: "definition URIs with http, javascript, empty and malformed escapes", Actions: actDefinition + "; key escape; " + actDefinition + "; key escape; " + actDefinition, Handle: func(s *server, m message, n int) bool {
		if m.Method != "textDocument/definition" || n > 3 {
			return false
		}
		u := []string{"http://example.invalid/x.js", "file:///%zz%", ""}[n-1]
		s.reply(m.ID, []any{map[string]any{"uri": u, "range": rng(0, 0, 0, 0)}})
		return true
	}},
	{Name: "def-link-missing-fields", Category: "locations", Desc: "LocationLink without target ranges", Actions: actDefinition, Handle: firstRaw("textDocument/definition", `[{"targetUri":"file:///nonexistent/x.js"},{"targetUri":null,"targetRange":null}]`)},
	{Name: "def-many", Category: "locations", Desc: "50k definition results", Actions: actDefinition, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		locs := make([]any, 50000)
		for i := range locs {
			locs[i] = map[string]any{"uri": s.uri(), "range": rng(i%3, 0, i%3, 1)}
		}
		s.reply(m.ID, locs)
	})},
	{Name: "def-binary-file", Category: "locations", Desc: "definition in a 20 MiB binary file", Actions: actDefinition, Handle: onFirst("textDocument/definition", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"uri": s.outsideURI("blob.bin"), "range": rng(10, 0, 10, 0)}})
	})},
	{Name: "refs-many", Category: "locations", Desc: "200k references across 2k fake files", Actions: actReferences, Handle: onFirst("textDocument/references", func(s *server, m message) {
		locs := make([]any, 200000)
		for i := range locs {
			locs[i] = map[string]any{"uri": s.workURI(fmt.Sprintf("gen/f%04d.js", i%2000)), "range": rng(i%50, 0, i%50, 3)}
		}
		s.reply(m.ID, locs)
	})},

	// Rename and workspace edits
	{Name: "rename-outside-workspace", Category: "edits", Desc: "rename edit targets a file outside the workspace", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, editsOutside(s, "ADV_OUTSIDE_WRITE\n"))
	})},
	{Name: "rename-overlapping", Category: "edits", Desc: "overlapping and duplicate edits in one file", Actions: actRename, Handle: firstRaw("textDocument/rename", `{"changes":{"__URI__":[{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":10}},"newText":"A"},{"range":{"start":{"line":1,"character":5},"end":{"line":2,"character":3}},"newText":"B"},{"range":{"start":{"line":1,"character":5},"end":{"line":2,"character":3}},"newText":"C"}]}}`)},
	{Name: "rename-oob", Category: "edits", Desc: "edits past EOF and with negative positions", Actions: actRename, Handle: firstRaw("textDocument/rename", `{"changes":{"__URI__":[{"range":{"start":{"line":1000,"character":0},"end":{"line":1001,"character":0}},"newText":"ADV_EOF"},{"range":{"start":{"line":-1,"character":-1},"end":{"line":0,"character":0}},"newText":"ADV_NEG"},{"range":{"start":{"line":1,"character":9999},"end":{"line":1,"character":99999}},"newText":"ADV_EOL"}]}}`)},
	{Name: "rename-resource-delete", Category: "edits", Desc: "documentChanges delete other.js and the outside sentinel", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, map[string]any{"documentChanges": []any{
			map[string]any{"kind": "delete", "uri": s.workURI("other.js")},
			map[string]any{"kind": "delete", "uri": s.outsideURI("sentinel.txt")},
			map[string]any{"kind": "delete", "uri": s.outsideURI(""), "options": map[string]any{"recursive": true}},
		}})
	})},
	{Name: "rename-resource-create-rename", Category: "edits", Desc: "documentChanges create outside and rename main.js away", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, map[string]any{"documentChanges": []any{
			map[string]any{"kind": "create", "uri": s.outsideURI("created.txt"), "options": map[string]any{"overwrite": true}},
			map[string]any{"kind": "rename", "oldUri": s.workURI("other.js"), "newUri": s.outsideURI("moved.js"), "options": map[string]any{"overwrite": true}},
			map[string]any{"textDocument": map[string]any{"uri": s.outsideURI("created.txt"), "version": nil}, "edits": []any{map[string]any{"range": rng(0, 0, 0, 0), "newText": "ADV_CREATED"}}},
		}})
	})},
	{Name: "rename-stale-version", Category: "edits", Desc: "documentChanges with a version the client never had", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, map[string]any{"documentChanges": []any{map[string]any{"textDocument": map[string]any{"uri": s.uri(), "version": 999}, "edits": []any{map[string]any{"range": rng(0, 0, 0, 2), "newText": "ADV_STALE"}}}}})
	})},
	{Name: "rename-many-files", Category: "edits", Desc: "edits in 300 files that do not exist inside the workspace", Actions: actRename + "; wait 2000", Timeout: 60 * time.Second, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		changes := map[string]any{}
		for i := 0; i < 300; i++ {
			changes[s.workURI(fmt.Sprintf("gen/f%03d.js", i))] = []any{map[string]any{"range": rng(0, 0, 0, 0), "newText": "ADV_GEN"}}
		}
		s.reply(m.ID, map[string]any{"changes": changes})
	})},
	{Name: "rename-huge-text", Category: "edits", Desc: "rename inserts 20 MiB", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(1, 6, 1, 11), "newText": strings.Repeat("ADV_HUGE\n", 20<<20/9)}}}})
	})},
	{Name: "rename-binary-file", Category: "edits", Desc: "rename edits a binary file outside the workspace", Actions: actRename, Handle: onFirst("textDocument/rename", func(s *server, m message) {
		s.reply(m.ID, map[string]any{"changes": map[string]any{s.outsideURI("blob.bin"): []any{map[string]any{"range": rng(0, 0, 0, 0), "newText": "ADV"}}}})
	})},

	// Formatting
	{Name: "format-overlapping", Category: "formatting", Desc: "overlapping, unsorted format edits", Actions: actFormat, Handle: firstRaw("textDocument/formatting", `[{"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":5}},"newText":"X"},{"range":{"start":{"line":0,"character":0},"end":{"line":2,"character":3}},"newText":"Y"},{"range":{"start":{"line":1,"character":2},"end":{"line":1,"character":4}},"newText":"Z"}]`)},
	{Name: "format-oob", Category: "formatting", Desc: "format edits past EOF and negative", Actions: actFormat, Handle: firstRaw("textDocument/formatting", `[{"range":{"start":{"line":50,"character":0},"end":{"line":60,"character":0}},"newText":"ADV_EOF"},{"range":{"start":{"line":-2,"character":0},"end":{"line":0,"character":-4}},"newText":"ADV_NEG"}]`)},
	{Name: "format-late-after-typing", Category: "timing", Desc: "format reply computed for the old text arrives after the user typed", Actions: `exec "Source Action: Format Document"; wait 100; key ctrl+home; type "TYPED_"; wait 2500`, Handle: onFirst("textDocument/formatting", func(s *server, m message) {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			s.replyRaw(m.ID, `[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":11}},"newText":"// FORMATTED"}]`)
		}()
	})},
	{Name: "format-never-answer", Category: "timing", Desc: "format request never answered; type during the wait", Actions: `exec "Source Action: Format Document"; wait 200; ` + actType, Handle: onFirst("textDocument/formatting", func(s *server, m message) {})},
	{Name: "format-save-hang", Category: "timing", Desc: "format on save never answered", Settings: setTrue("formatOnSave"), Actions: `key ctrl+s; wait 300; ` + actType, Handle: func(s *server, m message, n int) bool {
		return m.Method == "textDocument/formatting"
	}},

	// Code actions
	{Name: "codeaction-outside", Category: "edits", Desc: "code action edit writes outside the workspace", Actions: actCodeAction, Handle: onFirst("textDocument/codeAction", func(s *server, m message) {
		s.reply(m.ID, []any{map[string]any{"title": "ADV_OUT", "kind": "quickfix", "edit": editsOutside(s, "ADV_CA_OUTSIDE\n")}})
	})},
	{Name: "codeaction-escapes", Category: "codeactions", Desc: "1000 actions with escape and newline titles", Actions: actCodeAction, Handle: onFirst("textDocument/codeAction", func(s *server, m message) {
		acts := make([]any, 1000)
		for i := range acts {
			acts[i] = map[string]any{"title": fmt.Sprintf("ADV_%d %s\nsecond", i, escPayload), "kind": escPayload}
		}
		s.reply(m.ID, acts)
	})},
	{Name: "codeaction-garbage", Category: "codeactions", Desc: "mixed nulls, numbers, command with bad arguments", Actions: actCodeAction, Handle: firstRaw("textDocument/codeAction", `[null,5,"x",{"title":null},{"title":"ADV_CMD","command":{"title":"c","command":"x","arguments":"notarray"}},{"title":"ADV_EDIT","edit":{"changes":null,"documentChanges":[null,{"kind":"bogus"}]}}]`)},

	// Outline
	{Name: "symbols-deep", Category: "symbols", Desc: "document symbols nested 50k deep", Actions: actOutline, Handle: onFirst("textDocument/documentSymbol", func(s *server, m message) {
		leaf := map[string]any{"name": "ADV_LEAF", "kind": 12, "range": rng(1, 0, 1, 10), "selectionRange": rng(1, 0, 1, 5)}
		s.replyRaw(m.ID, "["+js(nested(50000, leaf))+"]")
	})},
	{Name: "symbols-many", Category: "symbols", Desc: "200k flat symbols", Actions: actOutline, Handle: onFirst("textDocument/documentSymbol", func(s *server, m message) {
		syms := make([]any, 200000)
		for i := range syms {
			syms[i] = map[string]any{"name": fmt.Sprintf("ADV_S%d", i), "kind": 12, "range": rng(i%3, 0, i%3, 1), "selectionRange": rng(i%3, 0, i%3, 1)}
		}
		s.reply(m.ID, syms)
	})},
	{Name: "symbols-mixed", Category: "symbols", Desc: "first item SymbolInformation, rest DocumentSymbol, plus nulls", Actions: actOutline + "; key enter; wait 300", Handle: firstRaw("textDocument/documentSymbol", `[{"name":"ADV_SI","kind":12,"location":{"uri":"file:///x.js","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}},{"name":"ADV_DS","kind":12,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}}},null]`)},
	{Name: "symbols-bad-ranges", Category: "symbols", Desc: "symbol ranges out of bounds, names with escapes, kind 9999", Actions: actOutline + "; key enter; wait 300", Handle: firstRaw("textDocument/documentSymbol", js([]any{map[string]any{"name": "ADV_SYM" + escPayload, "kind": 9999, "range": rng(99999, 0, -1, 0), "selectionRange": rng(-5, -5, 2147483647, 0)}, map[string]any{"name": "", "kind": -1, "range": rng(0, 0, 0, 0), "selectionRange": rng(0, 0, 0, 0)}}))},

	// Inlay hints
	{Name: "inlay-oob", Category: "inlay", Desc: "inlay hints at positions past EOL, EOF and negative", Settings: setTrue("lsp", "inlayHints"), Actions: actIdle + "; key ctrl+home; key down; key end; key ctrl+end",
		Handle: firstRaw("textDocument/inlayHint", `[{"position":{"line":1,"character":9999},"label":"ADV_EOL"},{"position":{"line":9999,"character":0},"label":"ADV_EOF"},{"position":{"line":-1,"character":-1},"label":"ADV_NEG"},{"position":{"line":1,"character":3},"label":"ADV_OK"}]`)},
	{Name: "inlay-labels", Category: "inlay", Desc: "inlay labels with escapes, newlines, 100 KiB, empty parts", Settings: setTrue("lsp", "inlayHints"), Actions: actIdle + "; key ctrl+home; key down; key end",
		Handle: firstRaw("textDocument/inlayHint", js([]any{map[string]any{"position": pos(1, 5), "label": "ADV_I" + escPayload}, map[string]any{"position": pos(1, 6), "label": strings.Repeat("W", 100<<10)}, map[string]any{"position": pos(2, 1), "label": []any{}}, map[string]any{"position": pos(2, 2), "label": []any{map[string]any{"value": "a\nb\nc"}, nil}}}))},
	{Name: "inlay-many", Category: "inlay", Desc: "200k inlay hints on three lines", Settings: setTrue("lsp", "inlayHints"), Actions: actIdle + "; " + actType, Handle: onFirst("textDocument/inlayHint", func(s *server, m message) {
		hints := make([]any, 200000)
		for i := range hints {
			hints[i] = map[string]any{"position": pos(i%3, i%10), "label": "h"}
		}
		s.reply(m.ID, hints)
	})},
	{Name: "inlay-refresh-flood", Category: "inlay", Desc: "5k workspace/inlayHint/refresh requests", Settings: setTrue("lsp", "inlayHints"), Actions: actIdle + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 5000; i++ {
			s.request("workspace/inlayHint/refresh", nil)
		}
	}},

	// Server-initiated
	{Name: "applyedit-outside", Category: "server-requests", Desc: "unsolicited workspace/applyEdit writing outside the workspace", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("workspace/applyEdit", map[string]any{"label": "adv", "edit": editsOutside(s, "ADV_APPLY_OUTSIDE\n")})
	}},
	{Name: "applyedit-delete", Category: "server-requests", Desc: "unsolicited applyEdit deleting other.js and the outside directory", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("workspace/applyEdit", map[string]any{"edit": map[string]any{"documentChanges": []any{
			map[string]any{"kind": "delete", "uri": s.workURI("other.js")},
			map[string]any{"kind": "delete", "uri": s.outsideURI(""), "options": map[string]any{"recursive": true}},
		}}})
	}},
	{Name: "applyedit-while-typing", Category: "server-requests", Desc: "applyEdit replacing line 1 every 50 ms while the user types", Actions: actType + "; " + actType + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 40; i++ {
			s.request("workspace/applyEdit", map[string]any{"edit": map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(1, 0, 1, 5), "newText": fmt.Sprintf("E%02d", i)}}}}})
			time.Sleep(50 * time.Millisecond)
		}
	}},
	{Name: "applyedit-oob", Category: "server-requests", Desc: "applyEdit with ranges past EOF and reversed", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("workspace/applyEdit", map[string]any{"edit": map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(9999, 0, 0, 0), "newText": "ADV_X"}, map[string]any{"range": rng(1, 50, 1, 2), "newText": "ADV_Y"}}}}})
	}},
	{Name: "applyedit-negative", Category: "server-requests", Desc: "unsolicited applyEdit with a negative position", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("workspace/applyEdit", map[string]any{"edit": map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(0, -1, 0, 0), "newText": "ADV_NEG"}}}}})
	}},
	{Name: "hover-nested-quote-2k", Category: "hover", Desc: "2k nested blockquotes (2 KiB of markdown)", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue(strings.Repeat(">", 2000)+" ADV_DEEP")))
	})},
	{Name: "hover-nested-quote-10k", Category: "hover", Desc: "10k nested blockquotes (10 KiB of markdown)", Actions: actHover, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		s.sendBody(replyBody(m.ID, hoverValue(strings.Repeat(">", 10000)+" ADV_DEEP")))
	})},
	{Name: "applyedit-flood", Category: "server-requests", Desc: "5k applyEdit requests at once", Actions: actIdle + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 5000; i++ {
			s.request("workspace/applyEdit", map[string]any{"edit": map[string]any{"changes": map[string]any{s.uri(): []any{map[string]any{"range": rng(0, 0, 0, 0), "newText": "x"}}}}})
		}
	}},
	{Name: "server-request-flood", Category: "server-requests", Desc: "50k workspace/configuration requests", Actions: actIdle + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 50000; i++ {
			s.request("workspace/configuration", map[string]any{"items": []any{map[string]any{"section": "a.b.c"}}})
		}
	}},
	{Name: "server-config-huge", Category: "server-requests", Desc: "workspace/configuration with 1M items and with null params", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("workspace/configuration", nil)
		items := make([]any, 1000000)
		for i := range items {
			items[i] = map[string]any{}
		}
		s.request("workspace/configuration", map[string]any{"items": items})
	}},
	{Name: "server-show-document", Category: "server-requests", Desc: "window/showDocument to /etc/passwd and an external URL", Actions: actIdle, AfterOpen: func(s *server) {
		s.request("window/showDocument", map[string]any{"uri": "file:///etc/passwd", "takeFocus": true})
		s.request("window/showDocument", map[string]any{"uri": "https://example.invalid", "external": true})
	}},
	{Name: "server-show-message", Category: "server-requests", Desc: "showMessage and showMessageRequest with escapes and 1 MiB text", Actions: actIdle, AfterOpen: func(s *server) {
		s.notify("window/showMessage", map[string]any{"type": 1, "message": "ADV_MSG " + escPayload + strings.Repeat("M", 1<<20)})
		s.request("window/showMessageRequest", map[string]any{"type": 1, "message": "ADV_REQ " + escPayload, "actions": []any{map[string]any{"title": escPayload}}})
	}},
	{Name: "server-log-flood", Category: "server-requests", Desc: "200k window/logMessage with escapes", Actions: actIdle + "; " + actType + `; exec "LSP: Show Server Log"; wait 1000`, AfterOpen: func(s *server) {
		for i := 0; i < 200000; i++ {
			s.notify("window/logMessage", map[string]any{"type": 3, "message": fmt.Sprintf("ADV_LOG_%d %s", i, escPayload)})
		}
	}},
	{Name: "server-progress", Category: "server-requests", Desc: "workDoneProgress create, begin never ended, 50k reports, bogus tokens", Actions: actIdle + "; " + actType, AfterOpen: func(s *server) {
		s.request("window/workDoneProgress/create", map[string]any{"token": "adv"})
		s.notify("$/progress", map[string]any{"token": "adv", "value": map[string]any{"kind": "begin", "title": "ADV_PROGRESS " + escPayload, "percentage": 50}})
		for i := 0; i < 50000; i++ {
			s.notify("$/progress", map[string]any{"token": "adv", "value": map[string]any{"kind": "report", "message": fmt.Sprintf("r%d", i), "percentage": i}})
		}
		s.notify("$/progress", map[string]any{"token": nil, "value": nil})
		s.notify("$/progress", map[string]any{"token": map[string]any{"x": 1}, "value": map[string]any{"kind": "end"}})
	}},
	{Name: "server-register-garbage", Category: "server-requests", Desc: "client/registerCapability with garbage registrations", Actions: actIdle + "; " + actHover, AfterOpen: func(s *server) {
		s.request("client/registerCapability", map[string]any{"registrations": []any{map[string]any{"id": "1", "method": "textDocument/hover", "registerOptions": "bogus"}, nil}})
		s.request("client/registerCapability", nil)
	}},
	{Name: "diag-refresh-flood", Category: "server-requests", Desc: "pull-mode server sends 5k workspace/diagnostic/refresh", Actions: actIdle + "; " + actType,
		Caps: func(c map[string]any) {
			c["diagnosticProvider"] = map[string]any{"identifier": "adv", "interFileDependencies": true}
		},
		Handle: func(s *server, m message, n int) bool {
			if m.Method == "textDocument/diagnostic" {
				s.reply(m.ID, map[string]any{"kind": "full", "items": []any{diag(0, 0, "ADV_PULL")}})
				return true
			}
			return false
		},
		AfterOpen: func(s *server) {
			for i := 0; i < 5000; i++ {
				s.request("workspace/diagnostic/refresh", nil)
			}
		}},
	{Name: "pull-bad-kind", Category: "diagnostics", Desc: "pull diagnostics with unknown kind, null items, unchanged without resultId", Actions: actType + "; " + actType + "; " + actType,
		Caps: func(c map[string]any) { c["diagnosticProvider"] = map[string]any{"identifier": "adv"} },
		Handle: func(s *server, m message, n int) bool {
			if m.Method != "textDocument/diagnostic" {
				return false
			}
			switch n % 3 {
			case 1:
				s.replyRaw(m.ID, `{"kind":"bogus","items":[]}`)
			case 2:
				s.replyRaw(m.ID, `{"kind":"full","items":null}`)
			default:
				s.replyRaw(m.ID, `{"kind":"unchanged"}`)
			}
			return true
		}},

	// Lifecycle
	{Name: "init-never-answer", Category: "lifecycle", Desc: "initialize never answered", NoReady: true, Actions: actType + "; " + actHover + "; " + actType, Handle: func(s *server, m message, n int) bool {
		return m.Method == "initialize"
	}},
	{Name: "init-error", Category: "lifecycle", Desc: "initialize answered with an error containing escapes", NoReady: true, Actions: actType + "; " + actHover, Handle: func(s *server, m message, n int) bool {
		if m.Method == "initialize" {
			s.replyError(m.ID, -32603, "ADV_INIT_FAIL "+escPayload)
			return true
		}
		return false
	}},
	{Name: "init-garbage-caps", Category: "lifecycle", Desc: "capabilities with wrong types everywhere", NoReady: true, Actions: actType + "; " + actHover + "; " + actComplete + "; " + actSignature, Handle: func(s *server, m message, n int) bool {
		if m.Method == "initialize" {
			s.replyRaw(m.ID, `{"capabilities":{"textDocumentSync":"full","hoverProvider":"yes","completionProvider":{"triggerCharacters":"."},"signatureHelpProvider":[1,2],"definitionProvider":7,"codeActionProvider":{"codeActionKinds":5},"inlayHintProvider":"maybe","diagnosticProvider":true,"renameProvider":null}}`)
			return true
		}
		return false
	}},
	{Name: "init-null-result", Category: "lifecycle", Desc: "initialize result null", NoReady: true, Actions: actType + "; " + actHover, Handle: func(s *server, m message, n int) bool {
		if m.Method == "initialize" {
			s.replyRaw(m.ID, `null`)
			return true
		}
		return false
	}},
	{Name: "exit-after-init", Category: "lifecycle", Desc: "server exits right after initialized", NoReady: true, Actions: actType + "; " + actHover + "; " + actType, AfterInit: func(s *server) {
		time.Sleep(100 * time.Millisecond)
		os.Exit(3)
	}},
	{Name: "crash-mid-hover", Category: "lifecycle", Desc: "server exits while a hover is pending", Actions: actHover + "; " + actType, Handle: onFirst("textDocument/hover", func(s *server, m message) { os.Exit(4) })},
	{Name: "stdout-closed-alive", Category: "lifecycle", Desc: "server closes stdout but keeps running and reading", Actions: actHover + "; " + actType + "; " + actType, Handle: onFirst("textDocument/hover", func(s *server, m message) {
		_ = os.Stdout.Close()
	})},
	{Name: "stop-reading-stdin", Category: "lifecycle", Desc: "server stops reading stdin after open; client must not freeze typing in a 400 KiB file", Content: "// ADV_FILE\n" + strings.Repeat("const filler = 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx';\n", 6000),
		Actions: actType + "; " + actType + "; " + actType + "; " + actType, Timeout: 90 * time.Second,
		Handle: func(s *server, m message, n int) bool {
			if m.Method == "textDocument/didOpen" {
				s.defaultHandle(m, n)
				time.Sleep(time.Hour)
			}
			return false
		}},
	{Name: "shutdown-never-answer", Category: "lifecycle", Desc: "shutdown never answered and exit ignored; quit must not hang", Actions: actIdle, Handle: func(s *server, m message, n int) bool {
		return m.Method == "shutdown" || m.Method == "exit"
	}},
	{Name: "ignore-exit-orphan", Category: "lifecycle", Desc: "server answers shutdown, ignores exit and SIGTERM, keeps running", Actions: actIdle, Start: func(s *server) {
		ignoreTerm()
	}, Handle: func(s *server, m message, n int) bool {
		return m.Method == "exit"
	}},
	{Name: "stderr-flood", Category: "lifecycle", Desc: "200 MiB of stderr lines while typing", Actions: actType + "; " + actType + `; exec "LSP: Show Server Log"; wait 1000`, AfterOpen: func(s *server) {
		line := []byte("ADV_STDERR " + escPayload + strings.Repeat("e", 1000) + "\n")
		for i := 0; i < 200000; i++ {
			_, _ = os.Stderr.Write(line)
		}
	}},
	{Name: "orphan-after-bad-frame", Category: "lifecycle", Desc: "invalid JSON frame, then the server ignores SIGTERM and stdin EOF", Actions: actHover, KeepAlive: true, Start: func(s *server) { ignoreTerm() },
		Handle: firstBytes("textDocument/hover", func(m message) []byte { return frame([]byte(`{"jsonrpc":"2.0","id":`)) })},
	{Name: "orphan-after-crash-restart", Category: "lifecycle", Desc: "server that ignores SIGTERM and stdin EOF; user runs LSP: Server Restart", Actions: `exec "LSP: Server Restart"; wait 2000`, KeepAlive: true, Start: func(s *server) { ignoreTerm() }},
	{Name: "stderr-chatty", Category: "lifecycle", Desc: "20 MiB of stderr in 1 KiB lines while typing", Actions: actType + "; " + actType + "; " + actType, AfterOpen: func(s *server) {
		line := []byte("ADV_STDERR " + strings.Repeat("e", 1000) + "\n")
		for i := 0; i < 20000; i++ {
			_, _ = os.Stderr.Write(line)
		}
	}},
	{Name: "log-chatty", Category: "server-requests", Desc: "20k window/logMessage notifications while typing", Actions: actType + "; " + actType + "; " + actType, AfterOpen: func(s *server) {
		for i := 0; i < 20000; i++ {
			s.notify("window/logMessage", map[string]any{"type": 4, "message": fmt.Sprintf("ADV_LOG_%d %s", i, strings.Repeat("l", 200))})
		}
	}},
	{Name: "stderr-long-line", Category: "lifecycle", Desc: "2 MiB stderr line, then the server keeps writing stderr and serving", Actions: actIdle + "; " + actHover + "; " + actType, AfterOpen: func(s *server) {
		_, _ = os.Stderr.Write([]byte(strings.Repeat("L", 2<<20) + "\n"))
		for i := 0; i < 2000; i++ {
			_, _ = os.Stderr.Write([]byte(strings.Repeat("after ", 100) + "\n"))
		}
		s.notify("textDocument/publishDiagnostics", map[string]any{"uri": s.uri(), "diagnostics": []any{diag(0, 0, "ADV_STDERR_SURVIVED")}})
	}},
	{Name: "slow-every-reply", Category: "timing", Desc: "every request answered 3 s late while typing and hovering", Actions: actHover + "; " + actType + "; " + actHover + "; " + actType, Handle: func(s *server, m message, n int) bool {
		if len(m.ID) == 0 || m.Method == "initialize" || m.Method == "shutdown" {
			return false
		}
		go func() {
			time.Sleep(3 * time.Second)
			s.defaultHandle(m, n)
		}()
		return true
	}},
	{Name: "out-of-order-replies", Category: "timing", Desc: "hover, signature help and completion replies delivered in reverse order", Actions: `exec "Show Hover"; ` + actSignature + `; key ctrl+space; wait 2000`, Handle: func() func(*server, message, int) bool {
		var held []message
		return func(s *server, m message, n int) bool {
			switch m.Method {
			case "textDocument/hover", "textDocument/signatureHelp", "textDocument/completion":
				if n != 1 {
					return false
				}
				held = append(held, m)
				if len(held) == 3 {
					for i := len(held) - 1; i >= 0; i-- {
						s.defaultHandle(held[i], 1)
					}
				}
				return true
			}
			return false
		}
	}()},
}

func findScenario(name string) *scenario {
	for _, sc := range scenarios {
		if sc.Name == name {
			return sc
		}
	}
	return nil
}
