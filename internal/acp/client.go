// Package acp is a small Agent Client Protocol client: JSON-RPC 2.0 over the
// stdio of an agent process, one message per line.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("agent error %d: %s", e.Code, e.Message) }

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *RPCError        `json:"error,omitempty"`
}

type Client struct {
	// OnNotify receives notifications in the order the agent sent them.
	OnNotify func(method string, params json.RawMessage)
	// OnRequest answers requests from the agent. It runs in its own goroutine.
	// ctx ends when the agent withdraws the request ($/cancel_request) or the
	// agent process exits.
	OnRequest func(ctx context.Context, method string, params json.RawMessage) (any, *RPCError)

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan message
	inbound map[string]context.CancelFunc // requests from the agent, by raw id
	closed  error
	done    chan struct{}
}

// Pid is the agent process's id.
func (c *Client) Pid() int {
	if c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

// Start launches the agent process and begins reading its output.
func Start(ctx context.Context, argv []string, stderr io.Writer) (*Client, error) {
	if len(argv) == 0 {
		return nil, errors.New("acp: empty agent command")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("acp: start %s: %w", argv[0], err)
	}
	c := &Client{cmd: cmd, stdin: stdin, pending: map[int64]chan message{},
		inbound: map[string]context.CancelFunc{}, done: make(chan struct{})}
	go c.readLoop(stdout)
	return c, nil
}

func (c *Client) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 1<<20)
	var loopErr error
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 1 {
			var m message
			if json.Unmarshal(line, &m) == nil {
				c.dispatch(m)
			}
		}
		if err != nil {
			if err != io.EOF {
				loopErr = err
			}
			break
		}
	}
	waitErr := c.cmd.Wait()
	if loopErr == nil {
		loopErr = waitErr
	}
	if loopErr == nil {
		loopErr = errors.New("agent process exited")
	}
	c.mu.Lock()
	c.closed = loopErr
	for id, ch := range c.pending {
		ch <- message{Error: &RPCError{Code: -1, Message: loopErr.Error()}}
		delete(c.pending, id)
	}
	for id, cancel := range c.inbound {
		cancel()
		delete(c.inbound, id)
	}
	c.mu.Unlock()
	close(c.done)
}

func (c *Client) dispatch(m message) {
	switch {
	case m.Method == "" && m.ID != nil:
		var id int64
		if json.Unmarshal(*m.ID, &id) != nil {
			return
		}
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	case m.ID != nil:
		key := string(*m.ID)
		ctx, cancel := context.WithCancel(context.Background())
		c.mu.Lock()
		if c.closed != nil {
			cancel()
		} else {
			c.inbound[key] = cancel
		}
		c.mu.Unlock()
		go func() {
			defer func() {
				c.mu.Lock()
				delete(c.inbound, key)
				c.mu.Unlock()
				cancel()
			}()
			reply := message{JSONRPC: "2.0", ID: m.ID}
			var result any
			var rpcErr *RPCError
			if c.OnRequest != nil {
				result, rpcErr = c.OnRequest(ctx, m.Method, m.Params)
			} else {
				rpcErr = &RPCError{Code: -32601, Message: "method not supported"}
			}
			if rpcErr != nil {
				reply.Error = rpcErr
			} else {
				b, _ := json.Marshal(result)
				reply.Result = b
			}
			_ = c.write(reply)
		}()
	case m.Method == "$/cancel_request":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			c.mu.Lock()
			cancel := c.inbound[string(p.RequestID)]
			c.mu.Unlock()
			if cancel != nil {
				cancel()
			}
		}
	default:
		if c.OnNotify != nil {
			c.OnNotify(m.Method, m.Params)
		}
	}
}

func (c *Client) write(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(b, '\n'))
	return err
}

// Pending is a request that has been written to the agent and awaits its
// reply.
type Pending struct {
	c  *Client
	id int64
	ch chan message
}

// Begin writes a request and returns without waiting for the reply. The
// request is on the wire when Begin returns, so anything sent afterwards
// reaches the agent after it.
func (c *Client) Begin(method string, params any) (*Pending, error) {
	p, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return nil, c.closed
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()

	rawID := json.RawMessage(fmt.Sprintf("%d", id))
	if err := c.write(message{JSONRPC: "2.0", ID: &rawID, Method: method, Params: p}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	return &Pending{c: c, id: id, ch: ch}, nil
}

// Wait blocks for the reply and decodes the result into out (may be nil).
func (p *Pending) Wait(ctx context.Context, out any) error {
	select {
	case m := <-p.ch:
		if m.Error != nil {
			return m.Error
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		p.c.mu.Lock()
		delete(p.c.pending, p.id)
		p.c.mu.Unlock()
		return ctx.Err()
	}
}

// Call sends a request and waits for its reply.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	p, err := c.Begin(method, params)
	if err != nil {
		return err
	}
	return p.Wait(ctx, out)
}

// Notify sends a notification, which has no reply.
func (c *Client) Notify(method string, params any) error {
	p, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.write(message{JSONRPC: "2.0", Method: method, Params: p})
}

// Close ends the agent's input and waits for the process to exit.
func (c *Client) Close() {
	_ = c.stdin.Close()
	<-c.done
}
