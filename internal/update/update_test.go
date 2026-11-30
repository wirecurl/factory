package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// roundTripper sends every request to a handler.
type roundTripper struct{ h http.Handler }

func (rt roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	rt.h.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestSameBinaryIsOK(t *testing.T) {
	u := &Updater{Version: "a", Fetch: roundTripper{&Server{Version: "a"}}, Restart: func() {}}
	due, err := u.Once(context.Background())
	if err != nil || due {
		t.Fatalf("Once = %v, %v; want no update", due, err)
	}
	if s := u.State(); s.State != "ok" || s.Want != "a" {
		t.Fatalf("state %+v", s)
	}
}

func TestOtherBinaryIsFetchedAndChecked(t *testing.T) {
	// The server's "binary" is another file; the host's is this test's.
	dir := t.TempDir()
	next := []byte("the server's binary")
	srv := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case Path + "/id":
			sum, n, _ := sumBytes(next)
			_, _ = w.Write([]byte(`{"version":"b","sum":"` + sum + `","size":` + n + `}`))
		case Path:
			_, _ = w.Write(next)
		}
	})
	u := &Updater{Version: "a", Fetch: roundTripper{srv}, Restart: func() {}}
	target := filepath.Join(dir, "factory")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, _, _ := sumBytes(next)
	if err := u.fetch(context.Background(), target, Binary{Sum: sum}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != string(next) {
		t.Fatalf("target holds %q", b)
	}
	// A wrong checksum leaves the old file in place.
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := u.fetch(context.Background(), target, Binary{Sum: "00"}); err == nil {
		t.Fatal("a binary with the wrong checksum was taken")
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatalf("target holds %q after a failed fetch", b)
	}
	if _, err := os.Stat(target + ".update"); !os.IsNotExist(err) {
		t.Fatal("the partial download was left behind")
	}
	// Without a way to restart, the host only reports.
	m := &Updater{Version: "a", Fetch: roundTripper{srv}}
	if due, err := m.Once(context.Background()); due || err != nil || m.State().State != "manual" {
		t.Fatalf("Once = %v, %v, %+v; want manual", due, err, m.State())
	}
}

func TestOldServer(t *testing.T) {
	u := &Updater{Version: "a", Fetch: roundTripper{http.NotFoundHandler()}, Restart: func() {}}
	if due, err := u.Once(context.Background()); due || err == nil {
		t.Fatalf("Once = %v, %v; want an error", due, err)
	}
}

func sumBytes(b []byte) (string, string, error) {
	f, err := os.CreateTemp("", "sum")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(f.Name())
	_, _ = f.Write(b)
	f.Close()
	s, n, err := sumFile(f.Name())
	return s, strconv.FormatInt(n, 10), err
}
