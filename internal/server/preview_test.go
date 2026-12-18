package server

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"factory/internal/host"
)

const testKey = "abcdefghij234567"

// previewTo publishes one app as port 3000 of the run with testKey.
func previewTo(t *testing.T, app http.Handler) (*httptest.Server, *[]string) {
	t.Helper()
	backend := httptest.NewServer(app)
	t.Cleanup(backend.Close)
	var dialed []string
	p := &Preview{Domain: "preview.example:8081", Dial: func(ctx context.Context, key string, port int) (net.Conn, error) {
		dialed = append(dialed, key)
		switch {
		case key != testKey:
			return nil, host.ErrNoPreview
		case port == 4000:
			return nil, &host.PortError{Msg: "nothing is listening on port 4000"}
		case port == 5000:
			return nil, host.ErrAsleep
		}
		return net.Dial("tcp", backend.Listener.Addr().String())
	}, Framer: func() string { return "https://factory.example" }}
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	return ts, &dialed
}

func get(t *testing.T, ts *httptest.Server, host, path string, header http.Header) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", ts.URL+path, nil)
	req.Host = host
	for k, v := range header {
		req.Header[k] = v
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestPreviewReachesTheAppAsIfOnLocalhost(t *testing.T) {
	ts, _ := previewTo(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.Redirect(w, r, "http://localhost:3000/home", http.StatusFound)
			return
		}
		io.WriteString(w, r.Host+" "+r.Header.Get("Origin")+" "+r.Header.Get("X-Forwarded-Host"))
	}))
	h := "3000-" + testKey + ".preview.example:8081"
	res := get(t, ts, h, "/", http.Header{"Origin": {"http://" + h}})
	body, _ := io.ReadAll(res.Body)
	// Nor does it hear of the public address: Next.js would compare the
	// origin with that, and refuse its own forms.
	if want := "localhost:3000 http://localhost:3000 "; string(body) != want {
		t.Fatalf("app saw %q, want %q", body, want)
	}
	res = get(t, ts, h, "/login", nil)
	if loc := res.Header.Get("Location"); loc != "http://"+h+"/home" {
		t.Fatalf("redirect to %q", loc)
	}
}

func TestPreviewExplainsWhatIsMissing(t *testing.T) {
	ts, dialed := previewTo(t, http.NotFoundHandler())
	for _, c := range []struct {
		host string
		code int
		says string
	}{
		{"preview.example", 404, "does not belong"},
		{"3000-" + testKey + ".other.example", 404, "does not belong"},
		{"3000-ABCDEFGHIJ234567x.preview.example", 404, "does not belong"},
		{"3000-zzzzzzzzzzzzzzzz.preview.example", 404, "No run is published"},
		{"4000-" + testKey + ".preview.example", 502, "Nothing is listening on port 4000"},
		{"5000-" + testKey + ".preview.example", 503, "asleep"},
	} {
		res := get(t, ts, c.host, "/", nil)
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.code || !strings.Contains(string(body), c.says) {
			t.Errorf("%s: %d %s", c.host, res.StatusCode, body)
		}
	}
	for _, k := range *dialed {
		if k != testKey && k != "zzzzzzzzzzzzzzzz" {
			t.Errorf("dialed with key %q", k)
		}
	}
}

func TestPicturesAreCheckedAndServed(t *testing.T) {
	ts, store := newTestServer(t)
	code, body := do(t, "POST", ts.URL+"/api/runs", `{"owner":"ada","images":[{"data":"`+base64.StdEncoding.EncodeToString([]byte("%PDF-1.4"))+`"}]}`)
	if code != 400 || !strings.Contains(body, "PNG, JPEG, GIF and WebP") {
		t.Fatalf("a PDF as picture: %d %s", code, body)
	}
	code, body = do(t, "POST", ts.URL+"/api/runs", `{"owner":"ada","images":[{"data":"not base64!"}]}`)
	if code != 400 || !strings.Contains(body, "base64") {
		t.Fatalf("bad base64: %d %s", code, body)
	}

	id := "20260101-000000-abcdef"
	if err := store.Put(&host.Run{ID: id, Owner: "ada", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
	name := strings.Repeat("ab", 32) + ".png"
	if err := os.MkdirAll(strings.TrimSuffix(store.AttachmentPath(id, name), name), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(store.AttachmentPath(id, name), png, 0o600)
	res, err := http.Get(ts.URL + "/api/runs/" + id + "/attachments/" + name)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || string(got) != string(png) {
		t.Fatalf("attachment: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if code, _ := do(t, "GET", ts.URL+"/api/runs/"+id+"/attachments/..%2Frun.json", ""); code != 404 {
		t.Fatalf("a path outside the attachments: %d", code)
	}
}

func TestDocsAreServedUnderDocs(t *testing.T) {
	mux := (&Server{}).Handler()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/docs", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/docs/" {
		t.Fatalf("/docs: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/docs/use/runs", nil))
	// With the site built, the page; without, a note how to build it.
	if rec.Code != http.StatusOK && !strings.Contains(rec.Body.String(), "make ui") {
		t.Fatalf("/docs/use/runs: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPreviewWhileTheSandboxSleepsOrWakes(t *testing.T) {
	p := &Preview{Domain: "preview.example",
		Dial: func(ctx context.Context, key string, port int) (net.Conn, error) {
			switch port {
			case 5000:
				return nil, host.ErrAsleep
			case 6000:
				return nil, host.ErrWaking
			case 6002:
				return nil, host.ErrStarting
			default:
				return nil, fmt.Errorf("%w: no credential for the run", host.ErrWakeFailed)
			}
		},
		WakeLink: func(key string, port int) string {
			return fmt.Sprintf("https://factory.example/wake/%s/%d", key, port)
		}}
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	at := func(port int) string { return fmt.Sprintf("%d-%s.preview.example", port, testKey) }

	res := get(t, ts, at(5000), "/", nil)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 503 || !strings.Contains(string(body), `href="https://factory.example/wake/`+testKey+`/5000"`) {
		t.Fatalf("asleep: %d %s", res.StatusCode, body)
	}
	if strings.Contains(string(body), "refresh") {
		t.Error("the asleep page reloads itself, though nothing will change")
	}

	res = get(t, ts, at(6000), "/", nil)
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != 503 || !strings.Contains(string(body), "Waking the sandbox") || !strings.Contains(string(body), `http-equiv="refresh"`) {
		t.Fatalf("waking: %d %s", res.StatusCode, body)
	}

	res = get(t, ts, at(6002), "/", nil)
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != 503 || !strings.Contains(string(body), "The sandbox is starting") || !strings.Contains(string(body), `http-equiv="refresh"`) {
		t.Fatalf("starting: %d %s", res.StatusCode, body)
	}

	res = get(t, ts, at(6001), "/", nil)
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != 502 || !strings.Contains(string(body), "no credential for the run") {
		t.Fatalf("wake failed: %d %s", res.StatusCode, body)
	}
}

func TestAVisitorStartsTheAppWithAButton(t *testing.T) {
	started := 0
	p := &Preview{Domain: "preview.example",
		Dial: func(ctx context.Context, key string, port int) (net.Conn, error) {
			switch port {
			case 5000:
				return nil, fmt.Errorf("%w (%w)", host.ErrAsleep, host.ErrCanStart)
			case 5001:
				return nil, fmt.Errorf("%w: The sandbox ran out of memory: it needed more than its limit of 2 GB.", host.ErrCrashed)
			default:
				return nil, fmt.Errorf("%w (%w)", &host.PortError{Msg: "nothing listens"}, host.ErrCanStart)
			}
		},
		Start: func(ctx context.Context, key string, port int) error {
			started++
			if port == 5001 {
				return fmt.Errorf("%w: The sandbox ran out of memory.", host.ErrCrashed)
			}
			return host.ErrWaking
		},
		WakeLink: func(key string, port int) string { return "https://factory.example/wake" }}
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	at := func(port int) string { return fmt.Sprintf("%d-%s.preview.example", port, testKey) }

	res := get(t, ts, at(5000), "/shop?x=1", nil)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 503 || !strings.Contains(string(body), `action="/.factory/start"`) || !strings.Contains(string(body), `value="/shop?x=1"`) {
		t.Fatalf("asleep: %d %s", res.StatusCode, body)
	}
	if started != 0 {
		t.Fatal("opening the page started the app")
	}

	post := func(port int, back string) *http.Response {
		req, _ := http.NewRequest("POST", ts.URL+"/.factory/start", strings.NewReader("back="+back))
		req.Host = at(port)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	res = post(5000, "%2Fshop%3Fx%3D1")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/shop?x=1" || started != 1 {
		t.Fatalf("start: %d to %q, started %d", res.StatusCode, res.Header.Get("Location"), started)
	}
	// It leads back only to a path of the preview itself.
	if res = post(5000, "%2F%2Fevil.example"); res.Header.Get("Location") != "/" {
		t.Fatalf("start with a foreign address went to %q", res.Header.Get("Location"))
	}
	if code := get(t, ts, at(5000), "/.factory/start", nil).StatusCode; code != http.StatusMethodNotAllowed {
		t.Fatalf("GET of the start address = %d", code)
	}

	// Nothing listening: the button, and the page keeps trying.
	res = get(t, ts, at(5002), "/", nil)
	body, _ = io.ReadAll(res.Body)
	if !strings.Contains(string(body), "Start the app") || !strings.Contains(string(body), "refresh") {
		t.Fatalf("nothing listening: %s", body)
	}

	// After a crash, no button: the reason and the way into Factory.
	res = get(t, ts, at(5001), "/", nil)
	body, _ = io.ReadAll(res.Body)
	if strings.Contains(string(body), "<form") || !strings.Contains(string(body), "ran out of memory") || !strings.Contains(string(body), "https://factory.example/wake") {
		t.Fatalf("crashed: %s", body)
	}
	res = post(5001, "%2F")
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != 503 || !strings.Contains(string(body), "ran out of memory") {
		t.Fatalf("start after a crash: %d %s", res.StatusCode, body)
	}
}

func TestAsleepPageWithoutAWakeLink(t *testing.T) {
	ts, _ := previewTo(t, http.NotFoundHandler())
	res := get(t, ts, "5000-"+testKey+".preview.example:8081", "/", nil)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 503 || strings.Contains(string(body), "<a ") {
		t.Fatalf("asleep without a link: %d %s", res.StatusCode, body)
	}
}

func TestFactoryMayFrameAnAppThatForbidsFrames(t *testing.T) {
	ts, _ := previewTo(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/csp":
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'")
		case "/xfo":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		case "/other":
			w.Header().Set("Content-Security-Policy", "default-src 'self'")
		}
	}))
	h := "3000-" + testKey + ".preview.example"
	for _, c := range []struct {
		path, xfo string
		csp       []string
	}{
		{"/csp", "", []string{"default-src 'self'; frame-ancestors https://factory.example; object-src 'none'"}},
		{"/xfo", "", []string{"frame-ancestors https://factory.example"}},
		{"/other", "", []string{"default-src 'self'"}},
		{"/", "", nil},
	} {
		res := get(t, ts, h, c.path, nil)
		if xfo, csp := res.Header.Get("X-Frame-Options"), res.Header.Values("Content-Security-Policy"); xfo != c.xfo || strings.Join(csp, "|") != strings.Join(c.csp, "|") {
			t.Errorf("%s: X-Frame-Options %q, Content-Security-Policy %q", c.path, xfo, csp)
		}
	}
}
