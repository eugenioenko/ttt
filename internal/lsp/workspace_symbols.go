package lsp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/eugenioenko/ttt/internal/jsonrpc"
)

// Bounds for a workspace/symbol reply. The transport ceiling (set on the
// connection in newClient) bounds bytes admitted to buffering; the reply
// ceilings below bound what this feature decodes and retains, before any
// per-record work beyond the record ceiling happens.
const (
	maxLSPMessageSize               = 32 << 20
	maxWorkspaceSymbolResponseBytes = 4 << 20
	maxWorkspaceSymbolRecords       = 1000
	maxWorkspaceSymbolTextRunes     = 256
)

var errWorkspaceSymbolResponseTooLarge = errors.New("workspace/symbol response exceeds size limit")

// boundWorkspaceSymbolError summarizes a server RPC error before it reaches
// a caller that logs or displays it: message sanitized and capped, payload
// dropped, code preserved. Non-RPC errors (local, bounded by construction)
// pass through unchanged so sentinels such as ErrClosed keep their identity.
func boundWorkspaceSymbolError(err error) error {
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) {
		return &jsonrpc.Error{
			Code:    rpcErr.Code,
			Message: SanitizeLSPText(rpcErr.Message, maxWorkspaceSymbolErrorRunes),
		}
	}
	return err
}

// maxWorkspaceSymbolErrorRunes bounds a server error message before it is
// logged or displayed; the success-result byte ceiling does not cover RPC
// errors, so they are summarized here instead.
const maxWorkspaceSymbolErrorRunes = 512

// SanitizeLSPText makes server-supplied text inert for display in a single
// UI field: ANSI escape sequences are removed whole, control, bidi, and
// line/paragraph-separator runes become spaces, the result is trimmed, and
// at most maxRunes runes are kept. Ordinary readable text, including
// non-ASCII and literal bracket text that is not an escape sequence, is
// unchanged.
func SanitizeLSPText(text string, maxRunes int) string {
	text = stripEscapeSequences(text)
	var b strings.Builder
	runes := 0
	for _, r := range text {
		if unicode.IsControl(r) || isBidiControl(r) || r == '\u2028' || r == '\u2029' {
			r = ' '
		}
		if maxRunes > 0 && runes >= maxRunes {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimSpace(b.String())
}

// stripEscapeSequences removes ANSI/ECMA-48 escape sequences whole — CSI
// (ESC [ ... final), OSC (ESC ] ... BEL or ST), DCS/SOS/PM/APC string
// sequences, and other ESC sequences — so no printable parameter remnants
// survive. A lone ESC or CSI introducer (U+009B) with no sequence after it
// is dropped.
func stripEscapeSequences(text string) string {
	if !strings.ContainsAny(text, "\x1b\u009b") {
		return text
	}
	runes := []rune(text)
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != '\x1b' && r != '\u009b' {
			b.WriteRune(r)
			continue
		}
		if r == '\u009b' {
			// C1 CSI: parameters/intermediates up to a final byte.
			i++
			for i < len(runes) && !(runes[i] >= 0x40 && runes[i] <= 0x7e) {
				i++
			}
			continue
		}
		if i+1 >= len(runes) {
			break
		}
		switch next := runes[i+1]; {
		case next == '[': // CSI
			i += 2
			for i < len(runes) && !(runes[i] >= 0x40 && runes[i] <= 0x7e) {
				i++
			}
		case next == ']': // OSC, terminated by BEL or ST (ESC \)
			i += 2
			for i < len(runes) && runes[i] != '\a' {
				if runes[i] == '\x1b' && i+1 < len(runes) && runes[i+1] == '\\' {
					i++
					break
				}
				i++
			}
		case next == 'P' || next == 'X' || next == '^' || next == '_': // DCS/SOS/PM/APC strings
			i += 2
			for i < len(runes) {
				if runes[i] == '\u009c' {
					break
				}
				if runes[i] == '\x1b' && i+1 < len(runes) && runes[i+1] == '\\' {
					i++
					break
				}
				i++
			}
		default: // other ESC sequence: intermediates then one final byte
			i++
			for i < len(runes) && runes[i] >= 0x20 && runes[i] <= 0x2f {
				i++
			}
			if i < len(runes) && runes[i] >= 0x30 && runes[i] <= 0x7e {
				// consumed as the final byte by the loop increment
			} else {
				i--
			}
		}
	}
	return b.String()
}

func isBidiControl(r rune) bool {
	switch r {
	case '\u061c', '\u202a', '\u202b', '\u202c', '\u202d', '\u202e', '\u2066', '\u2067', '\u2068', '\u2069', '\u200e', '\u200f', '\ufeff':
		return true
	}
	return false
}

// ValidPosition reports whether p is a position in LSP uinteger range.
func ValidPosition(p Position) bool {
	return p.Line >= 0 && p.Character >= 0 &&
		int64(p.Line) <= int64(math.MaxUint32) && int64(p.Character) <= int64(math.MaxUint32)
}

// ValidLocationRange reports whether r is a well-formed LSP range the
// editor can navigate to: every coordinate is present in uinteger range
// and the end is not before the start. An explicit (0,0) is valid.
func ValidLocationRange(r Range) bool {
	if !ValidPosition(r.Start) || !ValidPosition(r.End) {
		return false
	}
	if r.End.Line < r.Start.Line {
		return false
	}
	return r.End.Line > r.Start.Line || r.End.Character >= r.Start.Character
}

type workspaceSymbolProbe struct {
	Name          *string     `json:"name"`
	Kind          *SymbolKind `json:"kind"`
	ContainerName *string     `json:"containerName"`
	Location      *struct {
		URI   *string `json:"uri"`
		Range *struct {
			Start *workspacePositionProbe `json:"start"`
			End   *workspacePositionProbe `json:"end"`
		} `json:"range"`
	} `json:"location"`
}

type workspacePositionProbe struct {
	Line      *int `json:"line"`
	Character *int `json:"character"`
}

func (p *workspacePositionProbe) position() (Position, bool) {
	if p == nil || p.Line == nil || p.Character == nil {
		return Position{}, false
	}
	return Position{Line: *p.Line, Character: *p.Character}, true
}

// parseWorkspaceSymbols decodes a workspace/symbol reply under fixed
// ceilings: a reply over the byte ceiling is rejected before any decode,
// and at most maxWorkspaceSymbolRecords elements are decoded — records
// past the ceiling are never touched. Malformed records (missing or
// mistyped fields, invalid positions, unsupported URIs) are skipped
// individually and still count toward the record ceiling. Server text is
// sanitized and unused record data is dropped.
func parseWorkspaceSymbols(result json.RawMessage) ([]WorkspaceSymbol, error) {
	if len(result) > maxWorkspaceSymbolResponseBytes {
		return nil, errWorkspaceSymbolResponseTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(result))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("parse workspace/symbol result: %w", err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '[' {
		return nil, errors.New("parse workspace/symbol result: expected array")
	}
	var symbols []WorkspaceSymbol
	processed := 0
	for processed < maxWorkspaceSymbolRecords && dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("parse workspace/symbol result: %w", err)
		}
		processed++
		if sym, ok := decodeWorkspaceSymbol(raw); ok {
			symbols = append(symbols, sym)
		}
	}
	if processed < maxWorkspaceSymbolRecords {
		if _, err := dec.Token(); err != nil {
			return nil, fmt.Errorf("parse workspace/symbol result: %w", err)
		}
	}
	return symbols, nil
}

func decodeWorkspaceSymbol(raw json.RawMessage) (WorkspaceSymbol, bool) {
	var probe workspaceSymbolProbe
	if err := json.Unmarshal(raw, &probe); err != nil || probe.Name == nil || probe.Location == nil ||
		probe.Location.URI == nil || probe.Location.Range == nil {
		return WorkspaceSymbol{}, false
	}
	if _, ok := FilePathFromURI(*probe.Location.URI); !ok {
		return WorkspaceSymbol{}, false
	}
	start, okStart := probe.Location.Range.Start.position()
	end, okEnd := probe.Location.Range.End.position()
	if !okStart || !okEnd {
		return WorkspaceSymbol{}, false
	}
	rng := Range{Start: start, End: end}
	if !ValidLocationRange(rng) {
		return WorkspaceSymbol{}, false
	}
	name := SanitizeLSPText(*probe.Name, maxWorkspaceSymbolTextRunes)
	if name == "" {
		return WorkspaceSymbol{}, false
	}
	sym := WorkspaceSymbol{
		Name:     name,
		Location: Location{URI: *probe.Location.URI, Range: rng},
	}
	if probe.Kind != nil {
		sym.Kind = *probe.Kind
	}
	if probe.ContainerName != nil {
		sym.ContainerName = SanitizeLSPText(*probe.ContainerName, maxWorkspaceSymbolTextRunes)
	}
	return sym, true
}
