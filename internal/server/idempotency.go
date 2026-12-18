package server

import (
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
)

// An idempotency key lets a caller, such as a ticket system, send the same
// start again after a timeout without starting a second run: a repeat gets
// the run the first call started. Keys belong to the person who calls.
const (
	maxIdempotencyKey = 200
	keepIdempotency   = 30 * 24 * time.Hour
)

// keyRecord is what is kept per key. It is on disk before the run is
// started, so a repeat after a crash starts it with the same id.
type keyRecord struct {
	Run     string    `json:"runId"`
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

// keyClaim is a key held by the start that uses it.
type keyClaim struct {
	file   string
	runID  string
	unlock func()
}

// drop gives the key up when the start failed before its run could exist,
// so that the caller may correct the request and send it with the key.
func (c *keyClaim) drop() {
	if c != nil {
		_ = os.Remove(c.file)
	}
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
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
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

// claimKey takes a person's key for a start and gives the id the run is to
// have, on disk before it returns. It holds the key until the claim's
// unlock, so a repeat meanwhile waits for the run. When the key started a
// run already, or is not to be used, it answers itself and returns nil.
//
// A run is in the server's records or the queue from the moment it is
// started, and reaches a host only from the queue. A key whose run is in
// neither never got that far, so the repeat starts it, with the same id.
func (s *Server) claimKey(w http.ResponseWriter, user, key, hash string) *keyClaim {
	s.sweepKeys() // before taking the key's lock: it may sweep this key
	file := s.keyFile(user, key)
	unlock := s.lockKey(file)
	rec, err := readKey(file)
	switch {
	case err != nil:
		unlock()
		fail(w, http.StatusInternalServerError, "idempotency key: "+err.Error())
		return nil
	case rec != nil && rec.Request != hash:
		unlock()
		fail(w, http.StatusUnprocessableEntity, "this Idempotency-Key was used for a different request")
		return nil
	case rec != nil:
		if run, err := s.Store.Load(rec.Run); err == nil {
			unlock()
			s.decorate(run)
			replay(w, *run)
			return nil
		}
		if q := s.Fleet.Queued(rec.Run); q != nil {
			unlock()
			replay(w, host.Run{ID: rec.Run, State: host.StateQueued, Queue: q})
			return nil
		}
	default:
		rec = &keyRecord{Run: host.NewRunID(), Request: hash, Created: time.Now().UTC()}
		if err := writeKey(file, *rec); err != nil {
			unlock()
			fail(w, http.StatusInternalServerError, "idempotency key: "+err.Error())
			return nil
		}
	}
	return &keyClaim{file: file, runID: rec.Run, unlock: unlock}
}

func replay(w http.ResponseWriter, run host.Run) {
	w.Header().Set("Idempotent-Replay", "true")
	writeJSON(w, http.StatusOK, run)
}
