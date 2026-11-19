// Minimal ACP client for the spike: starts the agent adapter, runs one prompt,
// and prints every JSON-RPC message in both directions as JSONL.
// Usage: node acp-client.mjs "<prompt>" [--resume <sessionId>]
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";

const args = process.argv.slice(2);
const resumeAt = args.indexOf("--resume");
const resumeId = resumeAt >= 0 ? args.splice(resumeAt, 2)[1] : null;
const prompt = args[0] ?? "Say hello in one sentence.";
const agentCmd = process.env.ACP_AGENT ?? "claude-agent-acp";

const agent = spawn(agentCmd, [], { stdio: ["pipe", "pipe", "inherit"] });
const started = Date.now();
const log = (dir, msg) =>
  console.log(JSON.stringify({ t: Date.now() - started, dir, msg }));

let nextId = 1;
const pending = new Map();
const send = (msg) => {
  log("out", msg);
  agent.stdin.write(JSON.stringify(msg) + "\n");
};
const request = (method, params) =>
  new Promise((resolve, reject) => {
    const id = nextId++;
    pending.set(id, { resolve, reject });
    send({ jsonrpc: "2.0", id, method, params });
  });

createInterface({ input: agent.stdout }).on("line", (line) => {
  if (!line.trim()) return;
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    return log("raw", line);
  }
  log("in", msg);
  if (msg.id !== undefined && msg.method === undefined) {
    const p = pending.get(msg.id);
    pending.delete(msg.id);
    if (msg.error) p?.reject(new Error(JSON.stringify(msg.error)));
    else p?.resolve(msg.result);
  } else if (msg.id !== undefined) {
    // Request from the agent. Approve permissions; refuse everything else.
    if (msg.method === "session/request_permission") {
      const options = msg.params?.options ?? [];
      const pick = options.find((o) => o.kind?.startsWith("allow")) ?? options[0];
      send({
        jsonrpc: "2.0",
        id: msg.id,
        result: { outcome: { outcome: "selected", optionId: pick?.optionId } },
      });
    } else {
      send({
        jsonrpc: "2.0",
        id: msg.id,
        error: { code: -32601, message: "not supported by spike client" },
      });
    }
  }
});

agent.on("exit", (code) => {
  log("exit", { code });
  process.exit(code ?? 0);
});

try {
  const init = await request("initialize", {
    protocolVersion: 1,
    clientCapabilities: { fs: { readTextFile: false, writeTextFile: false }, terminal: false },
  });
  let sessionId = resumeId;
  if (resumeId) {
    await request("session/load", { sessionId: resumeId, cwd: process.cwd(), mcpServers: [] });
  } else {
    sessionId = (await request("session/new", { cwd: process.cwd(), mcpServers: [] })).sessionId;
  }
  const result = await request("session/prompt", {
    sessionId,
    prompt: [{ type: "text", text: prompt }],
  });
  log("done", { sessionId, stopReason: result?.stopReason, agent: init?.agentInfo });
  agent.stdin.end();
} catch (err) {
  log("error", { message: String(err?.message ?? err) });
  agent.kill();
  process.exit(1);
}
