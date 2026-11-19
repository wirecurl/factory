# Spike

Answers the open questions from `KONZEPT.md` section 12 before any product code exists.

| Question | Result (2026-11-19, Hetzner VM, 2 vCPU / 4 GB, Ubuntu 26.04) |
|---|---|
| ACP adapter starts in a container and completes the handshake | yes |
| Works with a subscription token (`CLAUDE_CODE_OAUTH_TOKEN`) | yes |
| Works with an API key | not tested yet |
| Which events arrive | streamed text chunks, tool calls with status, file edits as diff (`oldText`/`newText`), session title, context usage, subscription limits (5-hour and 7-day window with utilization) |
| Session resumes in a new container on the same volumes | yes (`session/load`), the agent knew the earlier turn |
| Runs under gVisor (`RUNTIME=runsc`) | yes; about 3.8 s to a ready session versus 1.8 s with `runc` (one run each) |
| Token can stay outside the sandbox behind an egress proxy | yes; sandbox on an internal network with a placeholder token, proxy swaps in the real one. Only `/v1/messages` and `/api/hello` were requested |

Notes:
- The adapter is built on the Claude Agent SDK, the same base T3 Code uses for Claude.
- Under gVisor the sandbox could not resolve Docker's embedded DNS names; `run-proxied.sh` uses the proxy's IP.
- `/work` must be owned by the sandbox user before the volume is first mounted.
- The proxy test covers the model API only. Git, package registries and MCP targets still need an allowlist.

## Run

```sh
docker build -t factory-spike .
cp .env.example .env    # then fill in a token or key
./run.sh "Create hello.txt with one line" > run1.jsonl
./run.sh "What did you just create?" --resume <sessionId from run1> > run2.jsonl
```

Proxy variant, sandbox without credential and without internet:

```sh
./run-proxied.sh node /opt/acp-client.mjs "..." > run3.jsonl
docker rm -f factory-spike-proxy   # the proxy holds the credential, stop it afterwards
```

Output is JSONL, one line per JSON-RPC message, with `dir` = `out` (to agent), `in` (from agent).
