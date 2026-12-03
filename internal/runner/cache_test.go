package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUseCachePointsPackageManagersThere(t *testing.T) {
	for _, v := range cacheVars {
		t.Setenv(v[0], "")
		os.Unsetenv(v[0])
	}
	t.Setenv("npm_config_cache", "/image/npm") // set by the image: kept

	dir := t.TempDir()
	if !useCache(dir) {
		t.Fatal("a writable cache was not used")
	}
	if got := os.Getenv("UV_CACHE_DIR"); got != filepath.Join(dir, "uv") {
		t.Errorf("UV_CACHE_DIR = %q", got)
	}
	if got := os.Getenv("GOMODCACHE"); got != filepath.Join(dir, "go/mod") {
		t.Errorf("GOMODCACHE = %q", got)
	}
	if got := os.Getenv("npm_config_cache"); got != "/image/npm" {
		t.Errorf("npm_config_cache = %q, want the image's", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("the probe stayed behind: %v", entries)
	}
}

func TestUseCacheWithoutAWritableDirectory(t *testing.T) {
	for _, v := range cacheVars {
		t.Setenv(v[0], "")
		os.Unsetenv(v[0])
	}
	for _, dir := range []string{"", "relative", filepath.Join(t.TempDir(), "missing")} {
		if useCache(dir) {
			t.Errorf("%q was used", dir)
		}
	}
	if _, set := os.LookupEnv("UV_CACHE_DIR"); set {
		t.Error("a variable was set without a cache")
	}
}
