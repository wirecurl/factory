import assert from "node:assert/strict"
import { test } from "node:test"

import { isGenerated } from "./generated.ts"

test("lock files are generated, in any directory and any case", () => {
  for (const p of ["package-lock.json", "web/pnpm-lock.yaml", "go.sum", "Cargo.lock", "apps/api/Gemfile.lock", "uv.lock"]) {
    assert.equal(isGenerated(p), true, p)
  }
})

test("build output and vendored code are generated", () => {
  for (const p of ["dist/app.js", "web/node_modules/react/index.js", "vendor/github.com/x/y.go", "src/__snapshots__/a.test.ts.snap", "static/app.min.js", "static/app.js.map", "api/v1/api.pb.go", "src/schema.generated.ts"]) {
    assert.equal(isGenerated(p), true, p)
  }
})

test("ordinary source is not", () => {
  for (const p of ["src/webhooks/stripe.ts", "package.json", "go.mod", "README.md", "cmd/build/main.go", "build/Dockerfile", "out/report.md", "src/distribute.ts", "docs/vendors.md", "src/builder/index.ts"]) {
    assert.equal(isGenerated(p), false, p)
  }
})
