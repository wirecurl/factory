package hostapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/repo"
)

// Client calls one host. Errors that mean something keep their sentinel:
// host.ErrNotBusy, host.ErrNoRequest, host.ErrNoPreview, host.ErrAsleep and
// *host.PortError.
type Client struct {
	HTTP *http.Client
	Host string // only for messages
}

// RemoteError is a host's answer that is not one of the known sentinels.
type RemoteError struct {
	Status int
	Code   string
	Msg    string
}

func (e *RemoteError) Error() string { return e.Msg }

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://host"+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return readError(res)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	if raw, ok := out.(*[]byte); ok {
		*raw, err = io.ReadAll(res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func readError(res *http.Response) error {
	var e apiError
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if json.Unmarshal(b, &e) != nil || e.Error == "" {
		e.Error = fmt.Sprintf("host answered %s", res.Status)
	}
	switch e.Code {
	case CodeNotBusy:
		return host.ErrNotBusy
	case CodeNoRequest:
		return host.ErrNoRequest
	case CodeNoPreview:
		return host.ErrNoPreview
	case CodeAsleep:
		return host.ErrAsleep
	case CodeStarting:
		return host.ErrStarting
	case CodePort:
		return &host.PortError{Msg: e.Error}
	case CodeOccupied:
		return host.ErrOccupied
	}
	return &RemoteError{Status: res.StatusCode, Code: e.Code, Msg: e.Error}
}

func runPath(id string, rest string) string { return "/v1/runs/" + url.PathEscape(id) + rest }

func (c *Client) Info(ctx context.Context) (Info, error) {
	var in Info
	return in, c.do(ctx, "GET", "/v1/info", nil, &in)
}

func (c *Client) PutSettings(ctx context.Context, s host.Settings) error {
	return c.do(ctx, "PUT", "/v1/settings", s, nil)
}

func (c *Client) Turn(ctx context.Context, id string, req TurnRequest) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "POST", runPath(id, "/turns"), req, &run)
}

func (c *Client) Cancel(ctx context.Context, id string) error {
	return c.do(ctx, "POST", runPath(id, "/cancel"), nil, nil)
}

func (c *Client) Answer(ctx context.Context, id, request string, a event.Answer, by string) error {
	return c.do(ctx, "POST", runPath(id, "/requests/"+url.PathEscape(request)), AnswerRequest{Answer: a, By: by}, nil)
}

func (c *Client) SetConfig(ctx context.Context, id string, cfg map[string]string) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "PUT", runPath(id, "/config"), cfg, &run)
}

func (c *Client) Update(ctx context.Context, id string, req UpdateRequest) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "PATCH", runPath(id, ""), req, &run)
}

func (c *Client) Delete(ctx context.Context, id string) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "DELETE", runPath(id, ""), nil, &run)
}

func (c *Client) HandOver(ctx context.Context, id, by string) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "POST", runPath(id, "/handover?by="+url.QueryEscape(by)), nil, &run)
}

func (c *Client) Ask(ctx context.Context, id string, req AskRequest) (event.Aside, error) {
	var q event.Aside
	return q, c.do(ctx, "POST", runPath(id, "/asides"), req, &q)
}

func (c *Client) Wake(ctx context.Context, id string, req WakeRequest) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "POST", runPath(id, "/sandbox"), req, &run)
}

func (c *Client) Sleep(ctx context.Context, id, reason string) error {
	return c.do(ctx, "DELETE", runPath(id, "/sandbox?reason="+url.QueryEscape(reason)), nil, nil)
}

// SleepIdle puts the run's sandbox to sleep unless it is doing something
// for someone (host.ErrOccupied).
func (c *Client) SleepIdle(ctx context.Context, id, reason string) error {
	return c.do(ctx, "DELETE", runPath(id, "/sandbox?ifIdle=1&reason="+url.QueryEscape(reason)), nil, nil)
}

// Memory reports the host's memory and its awake sandboxes.
func (c *Client) Memory(ctx context.Context) (Memory, error) {
	var m Memory
	return m, c.do(ctx, "GET", "/v1/memory", nil, &m)
}

// StopApp stops the run's app in its live sandbox.
func (c *Client) StopApp(ctx context.Context, id string) error {
	return c.do(ctx, "POST", runPath(id, "/app/stop"), nil, nil)
}

func (c *Client) Inspect(ctx context.Context, id string, args ...string) ([]byte, error) {
	var out []byte
	return out, c.do(ctx, "POST", runPath(id, "/inspect"), args, &out)
}

// ReadRaw reads one file of the run's work state as it is.
func (c *Client) ReadRaw(ctx context.Context, id, rel string) ([]byte, error) {
	var b []byte
	return b, c.do(ctx, "GET", runPath(id, "/raw?path="+url.QueryEscape(rel)), nil, &b)
}

// Git commits or pushes in the run's live sandbox.
func (c *Client) Git(ctx context.Context, id string, req GitRequest) (repo.Result, error) {
	var res repo.Result
	return res, c.do(ctx, "POST", runPath(id, "/git"), req, &res)
}

// SetPullRequest records the pull request opened from the run's branch.
func (c *Client) SetPullRequest(ctx context.Context, id string, pr host.PullRequest) (host.Run, error) {
	var run host.Run
	return run, c.do(ctx, "PUT", runPath(id, "/pull-request"), pr, &run)
}

// NotePush records that the run's branch was pushed from its sandbox.
func (c *Client) NotePush(ctx context.Context, id string, refs []string) error {
	return c.do(ctx, "POST", runPath(id, "/pushed"), refs, nil)
}

// Note adds an event the central server saw happen to the run's log.
func (c *Client) Note(ctx context.Context, id string, e event.Event) error {
	return c.do(ctx, "POST", runPath(id, "/events"), e, nil)
}

// NoteRefused records that the run's sandbox was refused target on port, a
// destination off the server's allowlist.
func (c *Client) NoteRefused(ctx context.Context, id, target string, port int) error {
	return c.do(ctx, "POST", runPath(id, "/refused"), map[string]any{"target": target, "port": port}, nil)
}

// Logs reads what the servers of a run's awake sandbox printed; source
// "list" gives what there is to read, as JSON.
func (c *Client) Logs(ctx context.Context, id, source string) ([]byte, error) {
	var b []byte
	err := c.do(ctx, "GET", runPath(id, "/logs?source="+url.QueryEscape(source)), nil, &b)
	return b, err
}

// Saved opens a file kept of a run's work when its work state went.
func (c *Client) Saved(ctx context.Context, id, name string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://host"+runPath(id, "/saved/"+url.PathEscape(name)), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		return nil, readError(res)
	}
	return res.Body, nil
}

func (c *Client) GC(ctx context.Context, dryRun bool, req GCRequest) ([]host.Action, error) {
	var out []host.Action
	q := ""
	if dryRun {
		q = "?dryRun=1"
	}
	return out, c.do(ctx, "POST", "/v1/gc"+q, req, &out)
}

// SyncImage asks the host to check its sandbox image now.
func (c *Client) SyncImage(ctx context.Context) error {
	return c.do(ctx, "POST", "/v1/image", nil, nil)
}

// Dial opens a connection to a port in one of the host's sandboxes.
func (c *Client) Dial(ctx context.Context, key string, port int) (net.Conn, error) {
	return c.stream(ctx, "/v1/dial/"+url.PathEscape(key)+"/"+strconv.Itoa(port))
}

// Terminal opens a person's shell, by name, in the run's sandbox: what is
// written are frames (see package terminal), what is read its output.
func (c *Client) Terminal(ctx context.Context, runID, by string) (net.Conn, error) {
	return c.stream(ctx, "/v1/runs/"+url.PathEscape(runID)+"/terminal?by="+url.QueryEscape(by))
}

// stream opens a connection made of a request to path and its response.
func (c *Client) stream(ctx context.Context, path string) (net.Conn, error) {
	pr, pw := io.Pipe()
	// The connection outlives the dial; only the dial itself is bounded by ctx.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), "POST", "http://host"+path, pr)
	if err != nil {
		return nil, err
	}
	type result struct {
		res *http.Response
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := c.HTTP.Do(req)
		done <- result{res, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		pw.CloseWithError(ctx.Err())
		go func() {
			if r := <-done; r.res != nil {
				r.res.Body.Close()
			}
		}()
		return nil, ctx.Err()
	}
	if r.err != nil {
		pw.Close()
		return nil, r.err
	}
	if r.res.StatusCode != http.StatusOK {
		defer r.res.Body.Close()
		pw.Close()
		return nil, readError(r.res)
	}
	return &streamConn{r: r.res.Body, w: pw}, nil
}

// streamConn is a connection made of a request body and a response body.
type streamConn struct {
	r io.ReadCloser
	w *io.PipeWriter
}

func (s *streamConn) Read(p []byte) (int, error)  { return s.r.Read(p) }
func (s *streamConn) Write(p []byte) (int, error) { return s.w.Write(p) }
func (s *streamConn) Close() error {
	s.w.Close()
	return s.r.Close()
}
func (s *streamConn) CloseWrite() error                { return s.w.Close() }
func (s *streamConn) LocalAddr() net.Addr              { return streamAddr{} }
func (s *streamConn) RemoteAddr() net.Addr             { return streamAddr{} }
func (s *streamConn) SetDeadline(time.Time) error      { return nil }
func (s *streamConn) SetReadDeadline(time.Time) error  { return nil }
func (s *streamConn) SetWriteDeadline(time.Time) error { return nil }

type streamAddr struct{}

func (streamAddr) Network() string { return "factory-link" }
func (streamAddr) String() string  { return "sandbox" }

// Sync follows the host's runs and events. It calls fn for each item until
// the stream ends or fn fails.
func (c *Client) Sync(ctx context.Context, have map[string]int64, fn func(SyncItem) error) error {
	b, _ := json.Marshal(SyncRequest{Have: have})
	req, err := http.NewRequestWithContext(ctx, "POST", "http://host/v1/sync", bytes.NewReader(b))
	if err != nil {
		return err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return readError(res)
	}
	br := bufio.NewReaderSize(res.Body, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 1 {
			var item SyncItem
			if jerr := json.Unmarshal(line, &item); jerr != nil {
				return fmt.Errorf("sync: %w", jerr)
			}
			if ferr := fn(item); ferr != nil {
				return ferr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return errors.New("the host ended the sync")
			}
			return err
		}
	}
}
