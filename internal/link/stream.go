package link

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// DialStream makes a request whose body and response body together act as
// one connection, both ways at once. A request the other side does not
// answer with 200 OK comes back as the response, with its body unread, and
// no connection.
func DialStream(ctx context.Context, rt http.RoundTripper, url string, header http.Header) (net.Conn, *http.Response, error) {
	pr, pw := io.Pipe()
	// The connection outlives the dial; only the dial itself is bounded by ctx.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), "POST", url, pr)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	type result struct {
		res *http.Response
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := rt.RoundTrip(req)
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
		return nil, nil, ctx.Err()
	}
	if r.err != nil {
		pw.Close()
		return nil, nil, r.err
	}
	if r.res.StatusCode != http.StatusOK {
		pw.Close()
		return nil, r.res, nil
	}
	return &streamConn{r: r.res.Body, w: pw}, nil, nil
}

// ServeStream answers a DialStream request with 200 OK, then copies between
// the request and c both ways until one side ends. It returns how many
// bytes went up (from the asking side to c) and down.
func ServeStream(w http.ResponseWriter, r *http.Request, c net.Conn) (up, down int64) {
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	var sent atomic.Int64
	upDone := make(chan struct{})
	go func() {
		defer close(upDone)
		n, _ := io.Copy(c, r.Body)
		sent.Store(n)
		if cw, ok := c.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			down += int64(n)
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			break
		}
	}
	c.Close()
	select {
	case <-upDone:
	case <-time.After(time.Second):
	}
	return sent.Load(), down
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
func (streamAddr) String() string  { return "link" }
