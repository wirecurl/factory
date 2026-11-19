// Credential-injecting egress proxy for the spike.
// The sandbox talks plain HTTP to this proxy with a placeholder token.
// The proxy swaps in the real credential and forwards to the Anthropic API.
// It logs method, path and status only. Never headers or bodies.
import http from "node:http";
import https from "node:https";

const UPSTREAM = "api.anthropic.com";
const PLACEHOLDER = process.env.PLACEHOLDER ?? "sandbox-placeholder";
const oauth = process.env.CLAUDE_CODE_OAUTH_TOKEN;
const apiKey = process.env.ANTHROPIC_API_KEY;
if (!oauth && !apiKey) throw new Error("proxy needs CLAUDE_CODE_OAUTH_TOKEN or ANTHROPIC_API_KEY");

http
  .createServer((req, res) => {
    const headers = { ...req.headers, host: UPSTREAM };
    const sent = [];
    if (headers.authorization?.includes(PLACEHOLDER)) {
      sent.push("authorization");
      if (oauth) headers.authorization = `Bearer ${oauth}`;
      else delete headers.authorization;
    }
    if (headers["x-api-key"]?.includes(PLACEHOLDER)) {
      sent.push("x-api-key");
      if (apiKey) headers["x-api-key"] = apiKey;
      else delete headers["x-api-key"];
    }
    if (!oauth && apiKey) headers["x-api-key"] = apiKey;
    const up = https.request({ host: UPSTREAM, method: req.method, path: req.url, headers }, (r) => {
      console.log(`${req.method} ${req.url.split("?")[0]} -> ${r.statusCode} placeholder-in=[${sent}]`);
      res.writeHead(r.statusCode, r.headers);
      r.pipe(res);
    });
    up.on("error", (e) => {
      console.log(`${req.method} ${req.url.split("?")[0]} -> upstream error ${e.code}`);
      res.writeHead(502).end();
    });
    req.pipe(up);
  })
  .listen(8080, () => console.log("proxy listening on 8080"));
