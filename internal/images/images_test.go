package images

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// tinyImage makes an image of one file with docker import.
func tinyImage(t *testing.T, name string) Image {
	t.Helper()
	if exec.Command("docker", "version").Run() != nil {
		t.Skip("no docker here")
	}
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	_ = tw.WriteHeader(&tar.Header{Name: "hello.txt", Mode: 0o644, Size: 2})
	_, _ = tw.Write([]byte("hi"))
	_ = tw.Close()
	cmd := exec.Command("docker", "import", "-", name)
	cmd.Stdin = &b
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker import: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rmi", "-f", name).Run() })
	img, err := Inspect(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func TestAHostLoadsTheServersImage(t *testing.T) {
	const name = "factory-images-test:1"
	img := tinyImage(t, name)
	srv := &Server{Name: name}

	// What the server hands out.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", Path+"/id", nil))
	var got Image
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.ID != img.ID {
		t.Fatalf("id = %+v, want %s", got, img.ID)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", Path, nil))
	saved := rec.Body.Bytes()
	if zr, err := gzip.NewReader(bytes.NewReader(saved)); err != nil || rec.Header().Get("X-Image-Id") != img.ID {
		t.Fatalf("save: %v %v", err, rec.Header())
	} else if n, _ := io.Copy(io.Discard, zr); n < 1024 {
		t.Fatalf("save is %d bytes", n)
	}

	// A host with the same image has nothing to do.
	y := &Syncer{Name: name, Fetch: handlerTransport{srv}}
	if err := y.Once(context.Background()); err != nil || y.State().State != "ok" || y.State().Bytes != 0 {
		t.Fatalf("same image: %v %+v", err, y.State())
	}

	// A host without it loads it. The server's answers are kept, as the
	// image is gone here now.
	if out, err := exec.Command("docker", "rmi", "-f", name).CombinedOutput(); err != nil {
		t.Fatalf("rmi: %v %s", err, out)
	}
	idJSON, _ := json.Marshal(img)
	fixed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/id") {
			w.Write(idJSON)
			return
		}
		w.Write(saved)
	})
	y = &Syncer{Name: name, Fetch: handlerTransport{fixed}}
	if y.Problem() != "" {
		t.Fatalf("problem before the first check: %s", y.Problem())
	}
	if err := y.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := y.State(); s.State != "ok" || s.ID != img.ID || s.Bytes == 0 {
		t.Fatalf("after loading: %+v", s)
	}
}

func TestBuildFailureIsReported(t *testing.T) {
	if exec.Command("docker", "version").Run() != nil {
		t.Skip("no docker here")
	}
	srv := &Server{Name: "factory-images-test:broken", Dockerfile: []byte("FROM scratch\nRUN false\n")}
	if err := srv.StartBuild(); err != nil {
		t.Fatal(err)
	}
	if srv.StartBuild() == nil {
		t.Fatal("two builds at once")
	}
	for srv.State(context.Background()).Build.Running {
		time.Sleep(50 * time.Millisecond)
	}
	st := srv.State(context.Background())
	if st.Build.Error == "" || len(st.Build.Log) == 0 || st.Present {
		t.Fatalf("broken build: %+v", st.Build)
	}
}
