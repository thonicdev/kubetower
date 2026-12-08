// Package mcpserver is `kubetower mcp`: an MCP server over stdio that a
// person's own assistant starts, and that reads what the running desktop
// console already shows, through the console's own API.
//
// It holds no Kubernetes credential and never reads a kubeconfig. It finds the
// console running on this machine as a second launch does (internal/launch),
// asks it for a session through the mutual handoff (internal/auth, the `mcp`
// kind), and keeps that session's cookie in memory only. The console hands
// one only while its Settings switch is on, holds it to reads
// (internal/mcp/mcpgate) and records every request. With the console not running,
// or the switch off, every tool call fails with one short reason and nothing
// is read.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
	"github.com/thonicdev/kubetower/textutil"
)

// The short reasons a tool call fails with when nothing could be read.
var (
	// ErrNotRunning is no console on this machine to ask, or none that
	// proved it is this account's.
	ErrNotRunning = errors.New("KubeTower is not running on this machine")
	// ErrOff is the console's switch off: Settings, MCP server.
	ErrOff = errors.New("the MCP server is off in KubeTower's Settings")
)

// requestTimeout bounds one request to the console, the sign-in included. The
// console is on this machine, but a read reaches a cluster.
const requestTimeout = 60 * time.Second

// answerLimit bounds what is read of one answer.
const answerLimit = 32 << 20

// Console is the running console, as `kubetower mcp` reaches it.
type Console struct {
	// Find answers the running console's address and this account's launcher
	// secret, or why there is none.
	Find func() (addr, secret string, err error)
	// Handoff asks the console at addr for an MCP code (auth.RequestMCPHandoff).
	Handoff func(ctx context.Context, secret, addr string) (string, error)

	mu      sync.Mutex
	addr    string
	session *http.Client
}

// NewConsole is a Console that finds the console with find and asks it for a
// code with the real handoff.
func NewConsole(find func() (addr, secret string, err error)) *Console {
	return &Console{
		Find: find,
		Handoff: func(ctx context.Context, secret, addr string) (string, error) {
			return auth.RequestMCPHandoff(ctx, secret, addr, 5*time.Second)
		},
	}
}

// signIn opens a session: the handoff, then the code spent at the launch
// route, whose cookie stays in this process's memory. The redirect is never
// followed: its 302 is the answer.
func (c *Console) signIn(ctx context.Context) (string, *http.Client, error) {
	addr, secret, err := c.Find()
	if err != nil {
		return "", nil, ErrNotRunning
	}
	code, err := c.Handoff(ctx, secret, addr)
	switch {
	case errors.Is(err, auth.ErrMCPOff):
		return "", nil, ErrOff
	case err != nil:
		return "", nil, ErrNotRunning
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", nil, err
	}
	client := &http.Client{
		Jar:           jar,
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	target := "http://" + addr + api.LaunchPath + "?" + url.Values{auth.LaunchCodeParam: {code}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, ErrNotRunning
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	// A spent code lands on the root; a refused one on the sign-in page.
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		// The switch turned off between the handoff and the sign-in reads the
		// same as any refusal; the next call says which.
		return "", nil, fmt.Errorf("KubeTower did not open a session for kubetower mcp")
	}
	return addr, client, nil
}

// current is the session, opened if there is none.
func (c *Console) current(ctx context.Context) (string, *http.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != nil {
		return c.addr, c.session, nil
	}
	addr, client, err := c.signIn(ctx)
	if err != nil {
		return "", nil, err
	}
	c.addr, c.session = addr, client
	return addr, client, nil
}

// forget drops the session, so the next call opens another.
func (c *Console) forget(client *http.Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == client {
		c.session, c.addr = nil, ""
	}
}

// Get reads path (with query) for tool, and answers the body of a 200. A
// session that lapsed is opened again once. Every other answer is an error in
// one short sentence: the console not running, the switch off, or the
// console's own refusal.
func (c *Console) Get(ctx context.Context, tool, path string, query url.Values) (json.RawMessage, error) {
	body, _, err := c.call(ctx, http.MethodGet, tool, path, query, nil, answerLimit)
	return body, err
}

// Post sends body to path for tool, as the console's own pages send a write:
// JSON, with the request marker its write guard asks for. It answers as Get.
func (c *Console) Post(ctx context.Context, tool, path string, body []byte) (json.RawMessage, error) {
	answer, _, err := c.call(ctx, http.MethodPost, tool, path, nil, body, answerLimit)
	return answer, err
}

// Read is Get with the answer read up to limit bytes: more answers whether
// the console had more to say, which is then left unread.
func (c *Console) Read(ctx context.Context, tool, path string, query url.Values, limit int64) (body []byte, more bool, err error) {
	return c.call(ctx, http.MethodGet, tool, path, query, nil, limit)
}

func (c *Console) call(ctx context.Context, method, tool, path string, query url.Values, payload []byte, limit int64) ([]byte, bool, error) {
	for attempt := 0; ; attempt++ {
		addr, client, err := c.current(ctx)
		if err != nil {
			return nil, false, err
		}
		body, status, more, err := c.do(ctx, client, addr, method, tool, path, query, payload, limit)
		if err != nil {
			c.forget(client)
			return nil, false, err
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			c.forget(client)
			continue
		}
		if status == http.StatusOK {
			return body, more, nil
		}
		problem := problemOf(body)
		if problem.code == api.ProblemMCPOff {
			c.forget(client)
			return nil, false, ErrOff
		}
		if problem.text != "" {
			return nil, false, fmt.Errorf("KubeTower answered %d: %s", status, problem.text)
		}
		return nil, false, fmt.Errorf("KubeTower answered %d", status)
	}
}

func (c *Console) do(ctx context.Context, client *http.Client, addr, method, tool, path string, query url.Values,
	payload []byte, limit int64) ([]byte, int, bool, error) {
	target := "http://" + addr + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, 0, false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(mcpgate.ToolHeader, tool)
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(api.RequestMarker, "1")
	}
	resp, err := client.Do(req)
	if err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return nil, 0, false, errors.New("KubeTower did not answer in time")
		}
		return nil, 0, false, ErrNotRunning
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, 0, false, fmt.Errorf("KubeTower's answer could not be read")
	}
	more := int64(len(answer)) > limit
	if more {
		answer = answer[:limit]
	}
	return answer, resp.StatusCode, more, nil
}

// refusal is the console's refusal, in one line: an API problem's detail, or
// an extension's message and its detail.
type refusal struct {
	code api.ProblemCode
	text string
}

// maxSentence bounds a refusal said in plain text.
const maxSentence = 300

// problemOf reads a refusal, or none: a problem, or a refusal's first line
// when the console said it in plain text (an extra switched off).
func problemOf(body []byte) refusal {
	var p struct {
		Code    api.ProblemCode `json:"code"`
		Detail  string          `json:"detail"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		text := textutil.FirstLine(string(body))
		if len(text) > maxSentence || !utf8.ValidString(text) {
			return refusal{}
		}
		return refusal{text: text}
	}
	text := textutil.FirstLine(p.Detail)
	if message := textutil.FirstLine(p.Message); message != "" {
		text = message
		if detail := textutil.FirstLine(p.Detail); detail != "" {
			text += " " + detail
		}
	}
	return refusal{code: p.Code, text: text}
}

// Base is the address the console answers on, for the links a tool hands
// back; "" before any session.
func (c *Console) Base() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.addr == "" {
		return ""
	}
	return "http://" + c.addr
}
