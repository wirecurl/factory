package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/images"
	"factory/internal/vault"
)

func TestARepositorysSetupIsKeptAndItsVersionFilesRead(t *testing.T) {
	e := newEnv(t)
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Vault, e.srv.GitHubAPI = v, fakeGitHub(t).URL
	// The sandbox image is not there, so builds fail, after the setup is kept.
	e.srv.Repos = &images.Repos{Base: "factory-test-no-such-image"}
	if status, text := do(t, "PUT", e.ts.URL+"/api/git", `{"token":"github_pat_good1"}`); status != 200 {
		t.Fatalf("token: %d %s", status, text)
	}

	if code, body := do(t, "PUT", e.ts.URL+"/api/images/repos/octo/shop", `{"packages":["libpq5; rm -rf /"]}`); code != http.StatusBadRequest {
		t.Fatalf("a bad package: %d %s", code, body)
	}
	code, body := do(t, "PUT", e.ts.URL+"/api/images/repos/Octo/Shop", `{"packages":["libpango-1.0-0 libpq5"],"script":"echo hi"}`)
	var rs RepoSetup
	if code != 200 || json.Unmarshal([]byte(body), &rs) != nil {
		t.Fatalf("put: %d %s", code, body)
	}
	if rs.Repo != "octo/shop" || strings.Join(rs.Setup.Packages, " ") != "libpango-1.0-0 libpq5" || strings.Join(rs.Tools, " ") != "mise.toml" || rs.State == nil {
		t.Fatalf("setup %+v", rs)
	}
	if got := e.srv.Config.Get().Setups["octo/shop"]; got.Script != "echo hi" {
		t.Fatalf("kept %+v", got)
	}

	_, body = do(t, "GET", e.ts.URL+"/api/images/repos", "")
	var list []RepoSetup
	if json.Unmarshal([]byte(body), &list) != nil || len(list) != 1 || list[0].Repo != "octo/shop" {
		t.Fatalf("list %s", body)
	}
	// Without an image of its own, a run of the repository gets the
	// sandbox image.
	if img := e.srv.repoImage(t.Context(), "octo/shop"); img != "" {
		t.Fatalf("image %q", img)
	}

	if code, _ := do(t, "DELETE", e.ts.URL+"/api/images/repos/octo/shop", ""); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if len(e.srv.Config.Get().Setups) != 0 {
		t.Fatal("the setup stayed")
	}
	if code, _ := do(t, "POST", e.ts.URL+"/api/images/repos/octo/shop/build", ""); code != http.StatusNotFound {
		t.Fatalf("building without a setup: %d", code)
	}
}
