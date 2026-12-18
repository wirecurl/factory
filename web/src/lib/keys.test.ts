import assert from "node:assert/strict"
import { test } from "node:test"

import { shortcut } from "./keys.ts"

const press = (key: string, mods: { meta?: boolean; ctrl?: boolean; alt?: boolean; shift?: boolean } = {}) =>
  ({ key, metaKey: !!mods.meta, ctrlKey: !!mods.ctrl, altKey: !!mods.alt, shiftKey: !!mods.shift })

test("shortcuts take ⌘ on a Mac and Ctrl elsewhere, never the other", () => {
  assert.equal(shortcut(press("k", { meta: true }), true), "k")
  assert.equal(shortcut(press("k", { ctrl: true }), true), undefined)
  assert.equal(shortcut(press("K", { ctrl: true }), false), "k")
  assert.equal(shortcut(press("k", { meta: true }), false), undefined)
  assert.equal(shortcut(press("k"), false), undefined)
  assert.equal(shortcut(press("e", { meta: true, ctrl: true }), true), undefined)
})

test("Alt or Option takes a shortcut away, except for what it types", () => {
  assert.equal(shortcut(press("e", { ctrl: true, alt: true }), false), undefined)
  assert.equal(shortcut(press("∂", { meta: true, alt: true }), true), undefined)
  // [ and ] on a German keyboard: ⌥5 and ⌥6 on a Mac, AltGr+8 and 9 elsewhere
  assert.equal(shortcut(press("[", { meta: true, alt: true }), true), "[")
  assert.equal(shortcut(press("]", { ctrl: true, alt: true }), false), "]")
  assert.equal(shortcut(press("[", { meta: true }), true), "[")
})

test("the backslash key with Shift is one shortcut on either keyboard", () => {
  assert.equal(shortcut(press("\\", { meta: true }), true), "\\")
  // American: Shift gives |
  assert.equal(shortcut(press("|", { meta: true, shift: true }), true), "shift+\\")
  assert.equal(shortcut(press("|", { ctrl: true, shift: true }), false), "shift+\\")
  // German Mac: \ is ⌥⇧7 and | is ⌥7; German Windows: AltGr+ß and AltGr+<
  assert.equal(shortcut(press("\\", { meta: true, alt: true, shift: true }), true), "\\")
  assert.equal(shortcut(press("|", { meta: true, alt: true }), true), "shift+\\")
  assert.equal(shortcut(press("\\", { ctrl: true, alt: true }), false), "\\")
})
