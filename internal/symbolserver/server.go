package symbolserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

type document struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
	Text    string `json:"text"`
}

type overlay struct {
	version int
	text    string
	records []symbolindex.Record
}

type server struct {
	initialized, shutdown bool
	roots                 []string
	open                  map[string]overlay
	index                 *symbolindex.Index
	implementationIndex   implementationCache
	// inflight tracks running search workers by request ID. It is owned
	// by the receive loop; workers only receive immutable snapshots.
	inflight map[string]inflightRequest
}

type inflightRequest struct {
	cancel context.CancelFunc
	method string
}

type workerDone struct {
	id      string
	refresh bool
	err     error
}

const requestCancelledCode = -32800

// Serve receives messages on one goroutine and owns all document state on
// the receive loop. Long-running searches run in workers with per-request
// contexts fed from immutable snapshots, so $/cancelRequest notifications
// and replacement queries stay responsive while a scan is running.
func Serve(in io.Reader, out io.Writer, cacheDir string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rpc := jsonrpc.NewCodec(in, out)
	rpc.SetMaxContentLength(16 << 20)
	s := server{
		open:                make(map[string]overlay),
		implementationIndex: implementationCache{dir: cacheDir},
		inflight:            make(map[string]inflightRequest),
	}
	type incoming struct {
		msg jsonrpc.Message
		err error
	}
	messages := make(chan incoming, 16)
	go func() {
		for {
			msg, err := rpc.Receive()
			messages <- incoming{msg: msg, err: err}
			if err != nil {
				return
			}
		}
	}()
	completions := make(chan workerDone, 16)
	drainWorkers := func() {
		for len(s.inflight) > 0 {
			done := <-completions
			delete(s.inflight, done.id)
		}
	}
	for {
		select {
		case done := <-completions:
			delete(s.inflight, done.id)
			if done.err != nil {
				cancel()
				drainWorkers()
				return done.err
			}
			if done.refresh {
				s.refreshImplementations(ctx)
			}
		case item := <-messages:
			if item.err != nil {
				drainWorkers()
				return item.err
			}
			msg := item.msg
			if msg.JSONRPC != "2.0" || msg.Method == "" {
				continue
			}
			if !msg.HasID() {
				if msg.Method == "exit" {
					drainWorkers()
					if s.shutdown {
						return nil
					}
					return fmt.Errorf("exit received before shutdown")
				}
				if msg.Method == "$/cancelRequest" {
					s.cancelInflight(msg)
				} else if s.initialized && !s.shutdown {
					s.notify(msg)
				}
				continue
			}
			if err := s.handleRequest(rpc, ctx, msg, completions); err != nil {
				cancel()
				drainWorkers()
				return err
			}
		}
	}
}

// handleRequest runs on the receive loop. initialize/shutdown and error
// replies are synchronous; searches are dispatched to workers. A reply
// write failure is returned so Serve can stop instead of losing replies.
func (s *server) handleRequest(rpc *jsonrpc.Codec, ctx context.Context, msg jsonrpc.Message, completions chan<- workerDone) error {
	sendReply := func(result any, rpcErr *jsonrpc.Error) error {
		reply := jsonrpc.Reply{JSONRPC: "2.0", ID: msg.ID, Error: rpcErr}
		if rpcErr == nil {
			data, err := json.Marshal(result)
			if err != nil {
				return err
			}
			reply.Result = data
		}
		return rpc.Send(reply)
	}
	switch {
	case s.shutdown:
		return sendReply(nil, &jsonrpc.Error{Code: -32600, Message: "server already shut down"})
	case !s.initialized && msg.Method != "initialize":
		return sendReply(nil, &jsonrpc.Error{Code: -32002, Message: "server not initialized"})
	}
	switch msg.Method {
	case "workspace/symbol", "textDocument/references", "textDocument/implementation":
		return s.startWorker(rpc, ctx, msg, completions, sendReply)
	default:
		result, rpcErr := s.request(msg)
		if err := sendReply(result, rpcErr); err != nil {
			return err
		}
		if msg.Method == "initialize" && rpcErr == nil && s.hasImplementationCache() {
			s.refreshImplementations(ctx)
		}
		return nil
	}
}

func (s *server) startWorker(rpc *jsonrpc.Codec, serverCtx context.Context, msg jsonrpc.Message, completions chan<- workerDone, sendReply func(any, *jsonrpc.Error) error) error {
	invalidParams := &jsonrpc.Error{Code: -32602, Message: "invalid parameters"}
	var work func(ctx context.Context) (any, *jsonrpc.Error)
	switch msg.Method {
	case "workspace/symbol":
		var params struct {
			Query *string `json:"query"`
		}
		if json.Unmarshal(msg.Params, &params) != nil || params.Query == nil {
			return sendReply(nil, invalidParams)
		}
		snap := s.searchSnapshot()
		query := *params.Query
		work = func(ctx context.Context) (any, *jsonrpc.Error) {
			return searchSymbols(ctx, snap, query)
		}
	case "textDocument/references":
		var params lsp.ReferenceParams
		if json.Unmarshal(msg.Params, &params) != nil || !lsp.ValidPosition(params.Position) {
			return sendReply(nil, invalidParams)
		}
		path := localPath(params.TextDocument.URI)
		if path == "" {
			return sendReply(nil, invalidParams)
		}
		snap := s.referencesSnapshot(path)
		pos, includeDeclaration := params.Position, params.Context.IncludeDeclaration
		work = func(ctx context.Context) (any, *jsonrpc.Error) {
			return references(ctx, snap, path, pos, includeDeclaration)
		}
	case "textDocument/implementation":
		var params lsp.TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) != nil || !lsp.ValidPosition(params.Position) {
			return sendReply(nil, invalidParams)
		}
		path := localPath(params.TextDocument.URI)
		if path == "" {
			return sendReply(nil, invalidParams)
		}
		snap := s.implementationsSnapshot(path)
		pos := params.Position
		work = func(ctx context.Context) (any, *jsonrpc.Error) {
			return implementations(ctx, snap, path, pos)
		}
	}
	id := string(msg.ID)
	reqCtx, cancel := context.WithTimeout(serverCtx, 10*time.Second)
	s.inflight[id] = inflightRequest{cancel: cancel, method: msg.Method}
	go func() {
		defer cancel()
		result, rpcErr := work(reqCtx)
		if rpcErr == nil && errors.Is(reqCtx.Err(), context.Canceled) {
			rpcErr = &jsonrpc.Error{Code: requestCancelledCode, Message: "request cancelled"}
		}
		sendErr := sendReply(result, rpcErr)
		completions <- workerDone{
			id:      id,
			refresh: msg.Method == "workspace/symbol" || msg.Method == "textDocument/implementation",
			err:     sendErr,
		}
	}()
	return nil
}

func (s *server) cancelInflight(msg jsonrpc.Message) {
	var params struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(msg.Params, &params) != nil {
		return
	}
	id := string(params.ID)
	if entry, ok := s.inflight[id]; ok {
		entry.cancel()
		delete(s.inflight, id)
	}
}

func localPath(uri string) string {
	path, ok := lsp.FilePathFromURI(uri)
	if !ok || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	return filepath.Clean(path)
}

// Immutable per-request snapshots captured on the receive loop.

type searchSnapshot struct {
	index *symbolindex.Index
	roots []string
	open  map[string]bool
}

func (s *server) searchSnapshot() searchSnapshot {
	if s.index == nil {
		var records []symbolindex.Record
		paths := make([]string, 0, len(s.open))
		for path := range s.open {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		for _, path := range paths {
			records = append(records, s.open[path].records...)
		}
		s.index = symbolindex.Build(records)
	}
	open := make(map[string]bool, len(s.open))
	for path := range s.open {
		open[path] = true
	}
	return searchSnapshot{index: s.index, roots: s.searchRoots(), open: open}
}

type referencesSnapshot struct {
	docText string
	open    map[string]string
	roots   []string
}

func (s *server) referencesSnapshot(path string) referencesSnapshot {
	open := make(map[string]string, len(s.open))
	for p, doc := range s.open {
		open[p] = doc.text
	}
	return referencesSnapshot{docText: s.open[path].text, open: open, roots: s.searchRoots()}
}

type implementationsSnapshot struct {
	docText      string
	records      []symbolindex.Record
	parsed       map[string]bool
	cacheRecords []symbolindex.Record
	roots        []string
}

func (s *server) implementationsSnapshot(path string) implementationsSnapshot {
	s.implementationIndex.applyUpdates()
	var records []symbolindex.Record
	parsed := make(map[string]bool)
	for file, doc := range s.open {
		records = append(records, doc.records...)
		parsed[file] = true
	}
	return implementationsSnapshot{
		docText:      s.open[path].text,
		records:      records,
		parsed:       parsed,
		cacheRecords: slices.Clone(s.implementationIndex.records),
		roots:        s.searchRoots(),
	}
}

func (s *server) request(msg jsonrpc.Message) (any, *jsonrpc.Error) {
	switch {
	case s.shutdown:
		return nil, &jsonrpc.Error{Code: -32600, Message: "server already shut down"}
	case !s.initialized && msg.Method != "initialize":
		return nil, &jsonrpc.Error{Code: -32002, Message: "server not initialized"}
	}
	invalidParams := &jsonrpc.Error{Code: -32602, Message: "invalid parameters"}
	switch msg.Method {
	case "initialize":
		if s.initialized {
			return nil, &jsonrpc.Error{Code: -32600, Message: "server already initialized"}
		}
		var params struct {
			RootURI          string `json:"rootUri"`
			WorkspaceFolders []struct {
				URI string `json:"uri"`
			} `json:"workspaceFolders"`
		}
		if json.Unmarshal(msg.Params, &params) != nil {
			return nil, invalidParams
		}
		if params.WorkspaceFolders == nil {
			if root := localPath(params.RootURI); root != "" {
				s.roots = append(s.roots, root)
			}
		} else {
			for _, folder := range params.WorkspaceFolders {
				if root := localPath(folder.URI); root != "" {
					s.roots = append(s.roots, root)
				}
			}
		}
		s.initialized = true
		return map[string]any{"capabilities": map[string]any{
			"workspaceSymbolProvider": true,
			"referencesProvider":      true,
			"implementationProvider":  true,
			"textDocumentSync":        map[string]any{"openClose": true, "change": 1},
		}}, nil
	case "shutdown":
		s.shutdown = true
		return nil, nil
	default:
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "method not found"}
	}
}

func (s *server) notify(msg jsonrpc.Message) {
	var params struct {
		Document document `json:"textDocument"`
		Changes  []struct {
			Text  string          `json:"text"`
			Range json.RawMessage `json:"range"`
		} `json:"contentChanges"`
	}
	if json.Unmarshal(msg.Params, &params) != nil {
		return
	}
	doc := params.Document
	path := localPath(doc.URI)
	if path == "" || !strings.EqualFold(filepath.Ext(path), ".cs") {
		return
	}
	switch msg.Method {
	case "textDocument/didOpen":
	case "textDocument/didChange":
		old, ok := s.open[path]
		if !ok || doc.Version <= old.version || len(params.Changes) == 0 {
			return
		}
		for _, change := range params.Changes {
			if len(change.Range) != 0 {
				return
			}
			doc.Text = change.Text
		}
	case "textDocument/didClose":
		delete(s.open, path)
		s.index = nil
		return
	default:
		return
	}
	current := overlay{version: doc.Version}
	if len(doc.Text) <= symbolindex.MaxSourceBytes {
		current.text = strings.ReplaceAll(strings.ReplaceAll(doc.Text, "\r\n", "\n"), "\r", "\n")
		current.records = symbolindex.ExtractCSharp(path, []byte(current.text))
	}
	s.open[path] = current
	s.index = nil
}

func searchSymbols(ctx context.Context, snap searchSnapshot, query string) (any, *jsonrpc.Error) {
	const limit = 100
	query = strings.TrimSpace(query)
	if query == "" {
		return []symbol{}, nil
	}
	results := symbols(snap.index, query)
	if len(results) == limit {
		return results, nil
	}
	disk, err := ripgrepDeclarationSymbols(ctx, query, limit-len(results), snap.roots, snap.open)
	if err != nil && len(results) == 0 {
		return nil, &jsonrpc.Error{Code: -32803, Message: "workspace declaration search did not complete"}
	}
	return append(results, disk...), nil
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type span struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string `json:"uri"`
	Range span   `json:"range"`
}

type symbol struct {
	Name      string   `json:"name"`
	Kind      int      `json:"kind"`
	Container string   `json:"containerName,omitempty"`
	Location  location `json:"location"`
}

func symbols(index *symbolindex.Index, query string) []symbol {
	results := make([]symbol, 0)
	for _, r := range index.Search(query, 100) {
		results = append(results, symbol{
			Name: r.Name, Kind: r.Kind, Container: r.Container,
			Location: location{URI: lsp.FileURI(r.Path), Range: span{
				Start: position{Line: r.Line, Character: r.Col},
				End:   position{Line: r.EndLine, Character: r.EndCol},
			}},
		})
	}
	return results
}
