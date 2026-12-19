// Package opgg reads champion statistics from OP.GG's public MCP endpoint:
// win, pick and ban rates, builds, runes, skill order and counters computed
// from millions of ranked games, which the user's own games can't give.
//
// Only champion names, positions and a rank tier are ever sent: never a
// player name or anything else about the user.
package opgg

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Endpoint is OP.GG's MCP server (Streamable HTTP transport).
const Endpoint = "https://mcp-api.op.gg/mcp"

// ClientApp is sent with every call, as OP.GG asks of its MCP clients.
const ClientApp = "lolstat"

// Client talks to the MCP endpoint. It is safe for concurrent use.
type Client struct {
	URL  string
	HTTP *http.Client

	mu      sync.Mutex
	session string
	nextID  int
}

// New returns a client for the public endpoint.
func New() *Client {
	return &Client{URL: Endpoint, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

func (c *Client) post(ctx context.Context, body any) (*rpcResponse, string, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	c.mu.Lock()
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	c.mu.Unlock()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	sess := resp.Header.Get("Mcp-Session-Id")
	if resp.StatusCode == http.StatusAccepted { // notifications get no body
		return nil, sess, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, sess, fmt.Errorf("opgg: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, sess, err
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		raw = lastSSEData(raw)
	}
	var r rpcResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, sess, fmt.Errorf("opgg: bad response: %w", err)
	}
	return &r, sess, nil
}

// lastSSEData returns the data of the last event in a server-sent stream.
func lastSSEData(raw []byte) []byte {
	var last []byte
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		if d, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:")); ok {
			last = append([]byte(nil), bytes.TrimSpace(d)...)
		}
	}
	return last
}

func (c *Client) id() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

func (c *Client) initialize(ctx context.Context) error {
	r, sess, err := c.post(ctx, map[string]any{"jsonrpc": "2.0", "id": c.id(), "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
			"clientInfo": map[string]any{"name": ClientApp, "version": "1"}}})
	if err != nil {
		return err
	}
	if r != nil && r.Error != nil {
		return fmt.Errorf("opgg: %s", r.Error.Message)
	}
	c.mu.Lock()
	c.session = sess
	c.mu.Unlock()
	_, _, _ = c.post(ctx, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	return nil
}

// ErrNotFound means OP.GG does not know the champion (or has no data).
var ErrNotFound = errors.New("opgg: no data")

// Call runs a tool and returns its text answer.
func (c *Client) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	args["client_app"] = ClientApp
	for attempt := 0; attempt < 2; attempt++ {
		c.mu.Lock()
		noSession := c.session == ""
		c.mu.Unlock()
		if noSession {
			if err := c.initialize(ctx); err != nil {
				return "", err
			}
		}
		r, _, err := c.post(ctx, map[string]any{"jsonrpc": "2.0", "id": c.id(), "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		if err != nil {
			if attempt == 0 && strings.Contains(err.Error(), "HTTP 4") { // session expired: start over
				c.mu.Lock()
				c.session = ""
				c.mu.Unlock()
				continue
			}
			return "", err
		}
		if r.Error != nil {
			if strings.Contains(strings.ToLower(r.Error.Message), "unknown champion") {
				return "", ErrNotFound
			}
			return "", fmt.Errorf("opgg: %s", r.Error.Message)
		}
		var res struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(r.Result, &res); err != nil {
			return "", fmt.Errorf("opgg: bad result: %w", err)
		}
		if len(res.Content) == 0 {
			return "", ErrNotFound
		}
		if res.IsError {
			return "", fmt.Errorf("opgg: %s", res.Content[0].Text)
		}
		return res.Content[0].Text, nil
	}
	return "", errors.New("opgg: session could not be started")
}
