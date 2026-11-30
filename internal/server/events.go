package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"

	"factory/internal/event"
)

// logReader reads a run's event log from its start and keeps its place, so
// a stream can follow the file as it grows. The log holds one event per
// line and seq counts the lines, so every line has a seq even when it
// cannot be read.
type logReader struct {
	run     string
	br      *bufio.Reader
	partial []byte
	n       int64 // complete lines read so far: the seq of the next one
}

func newLogReader(run string, r io.Reader) *logReader {
	return &logReader{run: run, br: bufio.NewReaderSize(r, 1<<20)}
}

// next returns the next complete line and its seq; ok is false at the end
// of what is written so far. A line that is not the event its place says,
// because it does not parse or has another seq, is logged and comes back as
// a log.unreadable event with the seq of its place, so a reader sees the
// gap instead of losing it.
func (l *logReader) next() (seq int64, line []byte, ok bool) {
	for {
		chunk, err := l.br.ReadBytes('\n')
		l.partial = append(l.partial, chunk...)
		if err != nil {
			return 0, nil, false // an incomplete line waits for the rest
		}
		line = bytes.TrimSpace(l.partial)
		l.partial = l.partial[:0]
		if len(line) == 0 {
			continue
		}
		seq = l.n
		l.n++
		var head struct {
			Seq *int64 `json:"seq"`
		}
		why := ""
		switch err := json.Unmarshal(line, &head); {
		case err != nil:
			why = "does not parse: " + err.Error()
		case head.Seq == nil || *head.Seq != seq:
			why = "is not event " + strconv.FormatInt(seq, 10)
		}
		if why == "" {
			return seq, bytes.Clone(line), true
		}
		log.Printf("events: run %s: line %d of the log %s; read as %s", l.run, seq+1, why, event.LogUnreadable)
		e := event.New(event.LogUnreadable, map[string]string{"reason": "line " + strconv.FormatInt(seq+1, 10) + " of the log " + why})
		e.Seq, e.Run = seq, l.run
		b, _ := json.Marshal(e)
		return seq, b, true
	}
}

// eventPage is the event log read up to its current end, a page at a time.
type eventPage struct {
	Events []json.RawMessage `json:"events"`
	// LastSeq is the seq of the log's last event when it was read, -1 for
	// none.
	LastSeq int64 `json:"lastSeq"`
	// Next, when set, is the after of the next page: the limit cut this
	// one short of LastSeq.
	Next *int64 `json:"next,omitempty"`
}

const (
	defaultPageLimit = 1000
	maxPageLimit     = 10000
)

// pageEvents answers GET /api/runs/{id}/events?follow=false: the events
// after `after`, at most `limit`, as one JSON document, and the log's last
// seq at the time. A JSON document cannot end early without failing to
// parse, so a receiver always knows whether it got all of the page.
func (s *Server) pageEvents(w http.ResponseWriter, r *http.Request, id string, after int64) {
	limit := defaultPageLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxPageLimit {
			fail(w, http.StatusBadRequest, fmt.Sprintf("limit must be a number from 1 to %d", maxPageLimit))
			return
		}
		limit = n
	}
	page := eventPage{Events: []json.RawMessage{}, LastSeq: -1}
	f, err := os.Open(s.Store.EventsPath(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f != nil {
		defer f.Close()
		lr := newLogReader(id, f)
		last := after
		for {
			seq, line, ok := lr.next()
			if !ok {
				break
			}
			page.LastSeq = seq
			if seq > after && len(page.Events) < limit {
				page.Events, last = append(page.Events, line), seq
			}
		}
		if page.LastSeq > last {
			page.Next = &last
		}
	}
	writeJSON(w, http.StatusOK, page)
}
