package runner

import (
	"os"
	"path/filepath"
)

// The host mounts a volume of package caches shared by the runs of the
// repository and names it in FACTORY_CACHE. The runner points the package
// managers there, for itself and so for the agent, the app and the
// servers it starts, unless the image or the host set them already.

// cacheVars are the variables that move package managers' caches, and
// where each goes in the cache.
var cacheVars = [][2]string{
	{"UV_CACHE_DIR", "uv"},
	{"PIP_CACHE_DIR", "pip"},
	{"POETRY_CACHE_DIR", "poetry"},
	{"npm_config_cache", "npm"},
	{"npm_config_store_dir", "pnpm-store"},
	{"YARN_CACHE_FOLDER", "yarn"},
	{"YARN_GLOBAL_FOLDER", "yarn-berry"},
	{"BUN_INSTALL_CACHE_DIR", "bun"},
	{"COMPOSER_CACHE_DIR", "composer"},
	{"BUNDLE_USER_CACHE", "bundler"},
	{"GOMODCACHE", "go/mod"},
	{"GOCACHE", "go/build"},
	{"DENO_DIR", "deno"},
	{"MISE_CACHE_DIR", "mise"},
}

// useCache sets the cache variables to dir when it can be written, and
// reports whether it did.
func useCache(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	probe, err := os.CreateTemp(dir, ".factory-probe-")
	if err != nil {
		return false
	}
	probe.Close()
	os.Remove(probe.Name())
	for _, v := range cacheVars {
		if _, set := os.LookupEnv(v[0]); !set {
			os.Setenv(v[0], filepath.Join(dir, v[1]))
		}
	}
	return true
}
