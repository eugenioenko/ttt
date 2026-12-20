package symbolserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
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
}

func Serve(in io.Reader, out io.Writer, cacheDir string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rpc := jsonrpc.NewCodec(in, out)
	rpc.SetMaxContentLength(16 << 20)
	s := server{open: make(map[string]overlay), implementationIndex: implementationCache{dir: cacheDir}}
	for {
		msg, err := rpc.Receive()
		if err != nil {
			return err
		}
		if msg.JSONRPC != "2.0" || msg.Method == "" {
			continue
		}
		if !msg.HasID() {
			if msg.Method == "exit" {
				if s.shutdown {
					return nil
				}
				return fmt.Errorf("exit received before shutdown")
			}
			if s.initialized && !s.shutdown {
				s.notify(msg)
			}
			continue
		}
		result, rpcErr := s.request(msg)
		reply := jsonrpc.Reply{JSONRPC: "2.0", ID: msg.ID, Error: rpcErr}
		if rpcErr == nil {
			reply.Result, err = json.Marshal(result)
			if err != nil {
				return err
			}
		}
		if err := rpc.Send(reply); err != nil {
			return err
		}
		if msg.Method == "workspace/symbol" || msg.Method == "textDocument/implementation" ||
			(msg.Method == "initialize" && s.hasImplementationCache()) {
			s.refreshImplementations(ctx)
		}
	}
}

func localPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	path := lsp.URIToPath(uri)
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	return filepath.Clean(path)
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
	case "workspace/symbol":
		var params struct {
			Query *string `json:"query"`
		}
		if json.Unmarshal(msg.Params, &params) != nil || params.Query == nil {
			return nil, invalidParams
		}
		return s.search(*params.Query)
	case "textDocument/references":
		var params lsp.ReferenceParams
		if json.Unmarshal(msg.Params, &params) != nil || !lsp.ValidPosition(params.Position) {
			return nil, invalidParams
		}
		path := localPath(params.TextDocument.URI)
		if path == "" {
			return nil, invalidParams
		}
		return s.references(path, params.Position, params.Context.IncludeDeclaration)
	case "textDocument/implementation":
		var params lsp.TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) != nil || !lsp.ValidPosition(params.Position) {
			return nil, invalidParams
		}
		path := localPath(params.TextDocument.URI)
		if path == "" {
			return nil, invalidParams
		}
		return s.implementations(path, params.Position)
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

func (s *server) search(query string) (any, *jsonrpc.Error) {
	const limit = 100
	query = strings.TrimSpace(query)
	if query == "" {
		return []symbol{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
	results := symbols(s.index, query)
	if len(results) == limit {
		return results, nil
	}
	disk, err := s.ripgrepDeclarationSymbols(ctx, query, limit-len(results))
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
