package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"factory/internal/host"
	"factory/internal/hostapi"
)

// An idempotency key lets a caller, such as a ticket system, start a run
// more than once without starting more than one: a repeat with the same
// key gets the run the first call started. Keys belong to the person who
// calls.
const (
	maxIdempotencyKey = 200
	keepIdempotency   = 30 * 24 * time.Hour
)

// keyRecord is what is kept per key. It is written before the host is
// asked to start the run, so the run's id and host survive a crash.
type keyRecord struct {
	Run     string    `json:"runId"`
	Host    string    `json:"host"`
	Request string    `json:"requestHash"`
	Created time.Time `json:"created"`
}

// keyState serializes the calls with one key within the process.
type keyState struct {
	mu    sync.Mutex
	locks map[string]*keyLock
	swept time.Time
}

type keyLock struct {
	sync.Mutex
	users int
}

func (s *Server) keyDir() string { return filepath.Join(s.Store.Dir, "idempotency") }

// keyFile is where the record of a person's key is.
func (s *Server) keyFile(user, key string) string {
	sum := sha256.Sum256([]byte(user + "\x00" + key))
	return filepath.Join(s.keyDir(), hex.EncodeToString(sum[:])+".json")
}

// lockKey holds the lock of a key's file until the returned function runs.
func (s *Server) lockKey(file string) func() {
	k := &s.keys
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyLock{}
	}
	l := k.locks[file]
	if l == nil {
		l = &keyLock{}
		k.locks[file] = l
	}
	l.users++
	k.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		k.mu.Lock()
		if l.users--; l.users == 0 {
			delete(k.locks, file)
		}
		k.mu.Unlock()
	}
}

// readKey loads a key's record; nil when there is none or it has expired.
func readKey(file string) (*keyRecord, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec keyRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	if time.Since(rec.Created) > keepIdempotency {
		return nil, nil
	}
	return &rec, nil
}

// writeKey stores a key's record so that it is on disk once this returns.
func writeKey(file string, rec keyRecord) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(rec)
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), file); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// eachKey calls fn with every key record on disk.
func (s *Server) eachKey(fn func(file string, rec keyRecord)) {
	entries, _ := os.ReadDir(s.keyDir())
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		file := filepath.Join(s.keyDir(), e.Name())
		var rec keyRecord
		if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &rec) == nil {
			fn(file, rec)
		}
	}
}

// forgetKeys removes the keys that started a run, once it is deleted.
func (s *Server) forgetKeys(runID string) {
	s.eachKey(func(file string, rec keyRecord) {
		if rec.Run == runID {
			unlock := s.lockKey(file)
			_ = os.Remove(file)
			unlock()
		}
	})
}

// sweepKeys removes expired keys, at most once an hour.
func (s *Server) sweepKeys() {
	s.keys.mu.Lock()
	due := time.Since(s.keys.swept) > time.Hour
	if due {
		s.keys.swept = time.Now()
	}
	s.keys.mu.Unlock()
	if !due {
		return
	}
	s.eachKey(func(file string, rec keyRecord) {
		if time.Since(rec.Created) > keepIdempotency {
			unlock := s.lockKey(file)
			_ = os.Remove(file)
			unlock()
		}
	})
}

// requestHash is what tells a repeat from another request with the same
// key: everything the caller asked for.
func requestHash(body any) string {
	b, _ := json.Marshal(body)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// startOnce starts a new run for a person's idempotency key. The first
// call reserves the run's id and host for the key, then asks the host; a
// repeat gets the run. A key whose run is missing, because the server
// stopped between the two, starts it again with the same id on the same
// host, which refuses an id it has.
func (s *Server) startOnce(ctx context.Context, w http.ResponseWriter, user, key, hash, want string, req hostapi.TurnRequest) {
	s.sweepKeys() // before taking the key's lock: it may sweep this key
	file := s.keyFile(user, key)
	defer s.lockKey(file)()
	rec, err := readKey(file)
	if err != nil {
		fail(w, http.StatusInternalServerError, "idempotency key: "+err.Error())
		return
	}
	switch {
	case rec != nil && rec.Request != hash:
		fail(w, http.StatusUnprocessableEntity, "this Idempotency-Key was used for a different request")
		return
	case rec != nil:
		if run, err := s.Store.Load(rec.Run); err == nil {
			replay(w, run)
			return
		}
		if !s.Fleet.Hub.Connected(rec.Host) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "the host this run was started on is not connected; try again later with the same key", "run": rec.Run})
			return
		}
	default:
		hid, err := s.Fleet.Pick(want)
		if err != nil {
			fail(w, status(err), err.Error())
			return
		}
		rec = &keyRecord{Run: host.NewRunID(), Host: hid, Request: hash, Created: time.Now().UTC()}
		if err := writeKey(file, *rec); err != nil {
			fail(w, http.StatusInternalServerError, "idempotency key: "+err.Error())
			return
		}
	}
	req.NewID = rec.Run
	run, err := s.Fleet.Start(ctx, rec.Host, req)
	switch {
	case errors.Is(err, host.ErrExists):
		// It did start; the server has not heard of it yet.
		replay(w, s.awaitRun(rec))
	case err != nil:
		writeJSON(w, status(err), map[string]string{"error": err.Error(), "run": rec.Run})
	default:
		writeJSON(w, http.StatusAccepted, run)
	}
}

func replay(w http.ResponseWriter, run *host.Run) {
	w.Header().Set("Idempotent-Replay", "true")
	writeJSON(w, http.StatusOK, run)
}

// awaitRun waits a little for the host's copy of a run to reach the
// server, and makes do with its id and host if it does not.
func (s *Server) awaitRun(rec *keyRecord) *host.Run {
	for range 50 {
		if run, err := s.Store.Load(rec.Run); err == nil {
			return run
		}
		time.Sleep(100 * time.Millisecond)
	}
	return &host.Run{ID: rec.Run, Host: rec.Host}
}
