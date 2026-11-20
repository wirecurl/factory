package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"testing"

	"factory/internal/auth/authtest"
)

// TestLiveSetup makes an admin on a running server with a software passkey
// and writes an API key for it to a file, for trying a server end to end.
// It runs only with FACTORY_LIVE_URL (such as http://localhost:8080),
// FACTORY_LIVE_SETUP (a setup token) and FACTORY_LIVE_KEYFILE set.
func TestLiveSetup(t *testing.T) {
	base, token, keyFile := os.Getenv("FACTORY_LIVE_URL"), os.Getenv("FACTORY_LIVE_SETUP"), os.Getenv("FACTORY_LIVE_KEYFILE")
	if base == "" || token == "" || keyFile == "" {
		t.Skip("not against a live server")
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	post := func(path string, body any) map[string]any {
		b, ok := body.([]byte)
		if !ok {
			b, _ = json.Marshal(body)
		}
		req, _ := http.NewRequest("POST", base+path, bytes.NewReader(b))
		req.Header.Set("Origin", base)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode >= 300 {
			t.Fatalf("%s: %d %v", path, res.StatusCode, out)
		}
		return out
	}
	dev := authtest.NewDevice()
	begin := post("/api/auth/register/begin", map[string]string{"kind": "setup", "token": token, "name": "E2E test"})
	post("/api/auth/register/finish?flow="+begin["flow"].(string), dev.Create(t, begin["options"], base))
	key := post("/api/me/keys", map[string]string{"name": "e2e"})
	if err := os.WriteFile(keyFile, []byte(key["secret"].(string)), 0o600); err != nil {
		t.Fatal(err)
	}
}
