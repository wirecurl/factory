import assert from "node:assert/strict"
import { test } from "node:test"
import { inputMessage, noteOf, sizeMessage, terminalURL } from "./terminal.ts"

test("what is typed goes as an input frame, in UTF-8", () => {
  assert.deepEqual([...inputMessage("ä\r")], [0, 0xc3, 0xa4, 13])
})

test("the window's size goes as two numbers of two bytes", () => {
  assert.deepEqual([...sizeMessage(300, 40)], [1, 1, 44, 0, 40])
  assert.deepEqual([...sizeMessage(0, 70000.5)], [1, 0, 1, 0xff, 0xff])
})

test("a note from the server says why no shell opened", () => {
  assert.deepEqual(noteOf('{"error":"the run\'s sandbox is asleep","code":"asleep"}'), { error: "the run's sandbox is asleep", code: "asleep" })
  assert.deepEqual(noteOf('{"error":"no host","code":"other"}'), { error: "no host", code: undefined })
  assert.deepEqual(noteOf("broken"), { error: "broken" })
})

test("the shell is reached where the page is, encrypted as the page is", () => {
  assert.equal(terminalURL("r 1", { protocol: "https:", host: "factory.example" }), "wss://factory.example/api/runs/r%201/terminal")
  assert.equal(terminalURL("r1", { protocol: "http:", host: "localhost:5199" }), "ws://localhost:5199/api/runs/r1/terminal")
})
