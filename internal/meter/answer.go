package meter

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

// usage is the usage object of a Messages answer. Fields are pointers
// because a streamed answer sends them in parts: message_start has them
// all, message_delta repeats those that changed, as running totals.
type usage struct {
	Input         *int64 `json:"input_tokens"`
	CacheCreation *int64 `json:"cache_creation_input_tokens"`
	CacheRead     *int64 `json:"cache_read_input_tokens"`
	Output        *int64 `json:"output_tokens"`
	ByTTL         *struct {
		Minutes *int64 `json:"ephemeral_5m_input_tokens"`
		Hour    *int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	Speed string `json:"speed"`
	Geo   string `json:"inference_geo"`
}

// reading collects an answer's use while it passes.
type reading struct {
	a       Answer
	created int64 // cache writes before the split by duration is known
	split   bool
	seen    bool
}

func (r *reading) apply(model string, u *usage) {
	if model != "" {
		r.a.Model = model
	}
	if u == nil {
		return
	}
	r.seen = true
	set := func(dst *int64, v *int64) {
		if v != nil {
			*dst = *v
		}
	}
	set(&r.a.Tokens.Input, u.Input)
	set(&r.a.Tokens.CacheRead, u.CacheRead)
	set(&r.a.Tokens.Output, u.Output)
	set(&r.created, u.CacheCreation)
	if u.ByTTL != nil && (u.ByTTL.Minutes != nil || u.ByTTL.Hour != nil) {
		r.split = true
		set(&r.a.Tokens.CacheWrite, u.ByTTL.Minutes)
		set(&r.a.Tokens.CacheHour, u.ByTTL.Hour)
	}
	if u.Speed != "" {
		r.a.Fast = u.Speed == "fast"
	}
	if u.Geo != "" {
		r.a.Geo = u.Geo
	}
}

func (r *reading) answer() (Answer, bool) {
	if !r.seen {
		return Answer{}, false
	}
	a := r.a
	// Without the split, every cache write counts as a 5-minute one, the
	// default.
	if !r.split {
		a.Tokens.CacheWrite = r.created
	}
	return a, true
}

// Limits on what is kept while reading, so a large answer costs no memory.
const (
	maxLine = 64 << 10 // an event line of interest is far smaller
	maxBody = 1 << 20  // a whole answer that is not streamed
)

// Body wraps the body of a Messages answer. done gets the answer's use once
// the body is read to its end or closed, if it reported any. Streamed and
// plain answers are both read; the bytes pass through unchanged.
func Body(rc io.ReadCloser, contentType string, done func(Answer)) io.ReadCloser {
	return &body{ReadCloser: rc, stream: strings.HasPrefix(contentType, "text/event-stream"), done: done}
}

type body struct {
	io.ReadCloser
	stream bool
	done   func(Answer)
	once   sync.Once

	r        reading
	line     []byte
	skipping bool // the current line is too long to be of interest
	buf      bytes.Buffer
	tooBig   bool
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.stream {
		b.feed(p[:n])
	} else if !b.tooBig {
		if b.buf.Len()+n > maxBody {
			b.tooBig, b.buf = true, bytes.Buffer{}
		} else {
			b.buf.Write(p[:n])
		}
	}
	if err != nil {
		b.finish()
	}
	return n, err
}

func (b *body) Close() error {
	b.finish()
	return b.ReadCloser.Close()
}

// feed splits a stream into lines and reads the events that carry use.
func (b *body) feed(p []byte) {
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if !b.skipping {
			if len(b.line)+len(chunk) > maxLine {
				b.skipping, b.line = true, b.line[:0]
			} else {
				b.line = append(b.line, chunk...)
			}
		}
		if i < 0 {
			return
		}
		if !b.skipping {
			b.event(b.line)
		}
		b.line, b.skipping = b.line[:0], false
		p = p[i+1:]
	}
}

func (b *body) event(line []byte) {
	data, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte("data:"))
	if !ok || !(bytes.Contains(data, []byte(`"message_start"`)) || bytes.Contains(data, []byte(`"message_delta"`))) {
		return
	}
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Model string `json:"model"`
			Usage *usage `json:"usage"`
		} `json:"message"`
		Usage *usage `json:"usage"`
	}
	if json.Unmarshal(data, &e) != nil {
		return
	}
	switch e.Type {
	case "message_start":
		b.r.apply(e.Message.Model, e.Message.Usage)
	case "message_delta":
		b.r.apply("", e.Usage)
	}
}

func (b *body) finish() {
	b.once.Do(func() {
		if !b.stream && !b.tooBig {
			var m struct {
				Model string `json:"model"`
				Usage *usage `json:"usage"`
			}
			if json.Unmarshal(b.buf.Bytes(), &m) == nil {
				b.r.apply(m.Model, m.Usage)
			}
			b.buf = bytes.Buffer{}
		}
		if a, ok := b.r.answer(); ok {
			b.done(a)
		}
	})
}
