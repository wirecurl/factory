import assert from "node:assert/strict"
import { test } from "node:test"

import { mod } from "./keys.ts"

test("shortcuts take ⌘ on a Mac and Ctrl elsewhere, never both or the other", () => {
  const keys = (metaKey: boolean, ctrlKey: boolean) => ({ metaKey, ctrlKey })
  assert.equal(mod(keys(true, false), true), true)
  assert.equal(mod(keys(false, true), true), false)
  assert.equal(mod(keys(false, true), false), true)
  assert.equal(mod(keys(true, false), false), false)
  assert.equal(mod(keys(true, true), true), false)
  assert.equal(mod(keys(false, false), false), false)
})
