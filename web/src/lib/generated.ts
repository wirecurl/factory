// Files nobody reads line by line: lock files, build output, vendored and
// generated code. The changes of a run fold them, so the diff that matters
// is not buried under a few thousand lines of package-lock.json.

const lockFiles = new Set([
  "package-lock.json",
  "npm-shrinkwrap.json",
  "pnpm-lock.yaml",
  "yarn.lock",
  "bun.lock",
  "bun.lockb",
  "deno.lock",
  "go.sum",
  "cargo.lock",
  "composer.lock",
  "gemfile.lock",
  "poetry.lock",
  "uv.lock",
  "pdm.lock",
  "pipfile.lock",
  "flake.lock",
  "packages.lock.json",
  "mix.lock",
  "pubspec.lock",
  "podfile.lock",
])

// Only directories that hold nothing else. "build" and "out" are left out
// on purpose: they are as often source (cmd/build, a Dockerfile's build/),
// and folding a real change away is worse than showing a generated one.
const generatedDirs = new Set(["node_modules", "vendor", "dist", ".next", "__snapshots__", "__generated__"])

const generatedNames = [/\.min\.(js|css)$/, /\.map$/, /\.snap$/, /\.pb\.go$/, /_pb2(_grpc)?\.py$/, /\.g\.dart$/, /[._-]generated\.[a-z]+$/, /\.gen\.[a-z]+$/]

// isGenerated says whether a path of the work tree is a lock file, build
// output, vendored or generated code.
export function isGenerated(path: string): boolean {
  const parts = path.toLowerCase().split("/")
  const name = parts.pop() ?? ""
  if (lockFiles.has(name)) return true
  if (parts.some((p) => generatedDirs.has(p))) return true
  return generatedNames.some((re) => re.test(name))
}
