package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

type Request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int   `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// Message is any message read from the peer, including requests that must be
// answered. ID stays raw so a string id can be echoed back exactly as sent.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// HasID treats "id": null like an absent id; some peers send it on
// notifications.
func (m *Message) HasID() bool {
	return len(m.ID) > 0 && string(m.ID) != "null"
}

func (m *Message) IsNotification() bool {
	return !m.HasID() && m.Method != ""
}

func (m *Message) IsRequest() bool {
	return m.HasID() && m.Method != ""
}

// Reply answers a peer request. Result must be set (to the JSON literal null
// if nothing else) unless Error is, because the protocol requires exactly one
// of the two.
type Reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

const (
	CodeMethodNotFound = -32601
	CodeInternalError  = -32603
	maxHeaderBytes     = 8 << 10
)

type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("jsonrpc error %d: %s", e.Code, e.Message)
}

// DecodeError means the body was read in full, so the next message can still
// be read.
type DecodeError struct {
	Err error
}

func (e *DecodeError) Error() string {
	return "undecodable message: " + e.Err.Error()
}

func (e *DecodeError) Unwrap() error {
	return e.Err
}

type Codec struct {
	reader           *bufio.Reader
	writer           io.Writer
	mu               sync.Mutex
	maxContentLength int
}

// FrameWriter accepts whole frames and may retain body, which Send never reuses.
type FrameWriter interface {
	WriteFrame(header string, body []byte) error
}

func NewCodec(r io.Reader, w io.Writer) *Codec {
	return &Codec{
		reader: bufio.NewReader(r),
		writer: w,
	}
}

// SetMaxContentLength bounds the body and enables an 8 KiB header limit.
// Zero leaves both unlimited for existing trusted transports.
func (c *Codec) SetMaxContentLength(n int) {
	c.maxContentLength = n
}

func (c *Codec) Send(msg any) error {
	return c.send(context.Background(), msg)
}

func (c *Codec) send(ctx context.Context, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if writer, ok := c.writer.(FrameWriter); ok {
		return writer.WriteFrame(header, data)
	}
	if _, err := io.WriteString(c.writer, header); err != nil {
		return err
	}
	_, err = c.writer.Write(data)
	return err
}

func (c *Codec) Receive() (Message, error) {
	var msg Message
	err := c.ReceiveInto(&msg)
	return msg, err
}

func (c *Codec) ReceiveInto(message any) error {
	contentLen := -1
	headerBytes := 0
	for {
		line, err := c.readHeaderLine(maxHeaderBytes - headerBytes)
		if err != nil {
			return err
		}
		headerBytes += len(line)
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if name, val, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil {
				return fmt.Errorf("bad Content-Length: %w", err)
			}
			if c.maxContentLength > 0 && n > c.maxContentLength {
				return fmt.Errorf("message of %d bytes exceeds the %d byte limit", n, c.maxContentLength)
			}
			if n < 0 || (contentLen >= 0 && contentLen != n) {
				return fmt.Errorf("invalid or conflicting Content-Length: %d", n)
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return fmt.Errorf("missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(c.reader, body); err != nil {
		return err
	}
	if err := json.Unmarshal(body, message); err != nil {
		return &DecodeError{Err: err}
	}
	return nil
}

func (c *Codec) readHeaderLine(remaining int) (string, error) {
	if c.maxContentLength <= 0 {
		return c.reader.ReadString('\n')
	}
	if remaining <= 0 {
		return "", fmt.Errorf("message headers exceed the %d byte limit", maxHeaderBytes)
	}
	var line []byte
	for {
		chunk, err := c.reader.ReadSlice('\n')
		size := len(line) + len(chunk)
		if size > remaining || err == bufio.ErrBufferFull && size == remaining {
			return "", fmt.Errorf("message headers exceed the %d byte limit", maxHeaderBytes)
		}
		line = append(line, chunk...)
		if err != bufio.ErrBufferFull {
			return string(line), err
		}
	}
}
