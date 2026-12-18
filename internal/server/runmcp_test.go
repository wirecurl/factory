package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/vault"
)

const mcpHeader = `{"Authorization":"Bearer fakeMCPToken0001"}`

func mcpEnv(t *testing.T) (*env, *vault.Vault) {
	e := newEnv(t)
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Vault = v
	return e, v
}

func TestANewRunsMCPServersAreChecked(t *testing.T) {
	e, v := mcpEnv(t)
	for body, mention := range map[string]string{
		`{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"http://wb.example.com/mcp"}]}`:                                         "https://",
		`{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"https://10.0.0.1/mcp"}]}`:                                              "not a public address",
		`{"prompt":"x","owner":"ada","mcp":[{"name":"w b","url":"https://wb.example.com/mcp"}]}`:                                       "not a name",
		`{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"https://wb.example.com","headers":{"Host":"x"}}]}`:                     "set by Factory",
		`{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"https://a.example.com"},{"name":"WB","url":"https://b.example.com"}]}`: "named twice",
	} {
		if code, res := do(t, "POST", e.ts.URL+"/api/runs", body); code != http.StatusBadRequest || !strings.Contains(res, mention) {
			t.Errorf("POST %s = %d %s, want 400 mentioning %q", body, code, res, mention)
		}
	}
	e.stored(t, "20260101-000000-abcdef")
	if code, res := do(t, "POST", e.ts.URL+"/api/runs/20260101-000000-abcdef/turns", `{"prompt":"x","mcp":[]}`); code != http.StatusBadRequest || !strings.Contains(res, "PUT /api/runs/{id}/mcp") {
		t.Errorf("mcp with a message: %d %s", code, res)
	}
	// A run that does not start keeps no secrets: this host cannot make
	// its volumes.
	t.Setenv("PATH", t.TempDir())
	code, res := do(t, "POST", e.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"https://wb.example.com/mcp","headers":`+mcpHeader+`}]}`)
	if code < 400 {
		t.Fatalf("started without Docker: %d %s", code, res)
	}
	if n := len(v.RunMCPs()); n != 0 {
		t.Fatalf("%d runs kept MCP headers after a failed start", n)
	}

	plain := newEnv(t)
	if code, res := do(t, "POST", plain.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","mcp":[{"name":"wb","url":"https://wb.example.com/mcp"}]}`); code != http.StatusBadRequest || !strings.Contains(res, "keeps no credentials") {
		t.Errorf("without a vault: %d %s", code, res)
	}
}

func TestOnlyTheOwnerAndAdminsReplaceARunsMCPServers(t *testing.T) {
	e, v := mcpEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, adaKey, _ := st.NewKey(ada.ID, "script")
	_, bobKey, _ := st.NewKey(bob.ID, "lagebrief")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	e.srv.Auth = &auth.Passkeys{Store: st}
	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "bob", State: host.StateIdle}
	e.mirror(t, run)
	if err := v.SetRunMCP(run.ID, []vault.MCPServer{{Name: "lagebrief", URL: "https://lb.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer fakeMCPToken0001"}}}); err != nil {
		t.Fatal(err)
	}

	put := func(key, id, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("PUT", e.ts.URL+"/api/runs/"+id+"/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := res.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return res.StatusCode, b.String()
	}
	get := func(key string) string {
		t.Helper()
		req, _ := http.NewRequest("GET", e.ts.URL+"/api/runs/"+run.ID, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var got struct {
			MCP json.RawMessage `json:"mcp"`
		}
		json.NewDecoder(res.Body).Decode(&got)
		return string(got.MCP)
	}
	if got := get(bobKey); got != `[{"name":"lagebrief","url":"https://lb.example.com/mcp"}]` {
		t.Fatalf("the run shows %s", got)
	}
	if got := get(cyKey); got != "" {
		t.Fatalf("another member sees the run's servers: %s", got)
	}

	rotated := `[{"name":"lagebrief","url":"https://lb.example.com/mcp","headers":{"authorization":"Bearer fakeMCPToken0002"}}]`
	if code, _ := put(cyKey, run.ID, rotated); code != http.StatusNotFound {
		t.Fatalf("another member: %d", code)
	}
	code, res := put(bobKey, run.ID, rotated)
	if code != http.StatusOK || res != `[{"name":"lagebrief","url":"https://lb.example.com/mcp"}]`+"\n" {
		t.Fatalf("the owner: %d %s", code, res)
	}
	if s, _ := v.MCPServerFor(run.ID, "lagebrief"); s.Headers["Authorization"] != "Bearer fakeMCPToken0002" {
		t.Fatalf("not rotated: %+v", s.Headers)
	}
	// The change is in the run's log, with who made it, and no secret.
	e.waitFor(t, "the change in the log", func() bool {
		b, _ := os.ReadFile(e.central.EventsPath(run.ID))
		return strings.Contains(string(b), event.MCPChanged)
	})
	b, _ := os.ReadFile(e.central.EventsPath(run.ID))
	if !strings.Contains(string(b), `"by":"Bob"`) || strings.Contains(string(b), "fakeMCP") {
		t.Fatalf("log = %s", b)
	}

	// An admin may as well; an empty list removes them.
	if code, res := put(adaKey, run.ID, `[]`); code != http.StatusOK || res != "[]\n" {
		t.Fatalf("an admin: %d %s", code, res)
	}
	if got := get(adaKey); got != "" {
		t.Fatalf("removed servers still show: %s", got)
	}
	for _, c := range []struct {
		id, body string
		want     int
	}{
		{run.ID, `{"name":"x"}`, http.StatusBadRequest},
		{run.ID, `[{"name":"x","url":"https://127.0.0.1"}]`, http.StatusBadRequest},
		{"20260101-000000-000000", `[]`, http.StatusNotFound},
		{"not-a-run", `[]`, http.StatusBadRequest},
	} {
		if code, res := put(adaKey, c.id, c.body); code != c.want {
			t.Errorf("PUT %s %s = %d %s, want %d", c.id, c.body, code, res, c.want)
		}
	}

	// A run whose work state is gone needs none, and its headers go.
	gone := &host.Run{ID: "20260101-000000-dddddd", Owner: "bob", State: host.StateExpired}
	e.mirror(t, gone)
	if code, _ := put(bobKey, gone.ID, `[]`); code != http.StatusConflict {
		t.Fatalf("expired run: %d", code)
	}
	v.SetRunMCP(gone.ID, []vault.MCPServer{{Name: "a", URL: "https://a.example.com"}})
	v.SetRunMCP("20260101-000000-eeeeee", []vault.MCPServer{{Name: "a", URL: "https://a.example.com"}}) // starting: no record yet
	v.SetRunMCP(run.ID, []vault.MCPServer{{Name: "a", URL: "https://a.example.com"}})
	e.srv.dropRunSecrets()
	switch {
	case v.RunMCP(gone.ID) != nil:
		t.Fatal("cleanup kept the servers of an expired run")
	case v.RunMCP("20260101-000000-eeeeee") == nil:
		t.Fatal("cleanup dropped the servers of a run that is starting")
	case v.RunMCP(run.ID) == nil:
		t.Fatal("cleanup dropped a live run's servers")
	}
}
