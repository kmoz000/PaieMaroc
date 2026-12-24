// Fault-injecting HTTP + WebSocket proxy in front of the local relay (or any
// local HTTP server). Instances are given the proxy URL, which stays stable
// while the upstream restarts on another port.
//
//   proxy.setTarget(url)          retarget (relay restarted)
//   proxy.setMode("pass")         forward everything
//   proxy.setMode("down")         drop every connection (and open WebSockets)
//   proxy.setLatency(ms)          delay each request / upgrade
//   proxy.setRateLimit(seconds)   answer POST …/events with the relay's own 429 body + Retry-After
//   proxy.dropSignals(kind, kid)  swallow POST …/signals of that kind (of kid, or anyone; "" kind: stop),
//                                 answered 200 as if the relay took them: a poste that never says it
//   proxy.dropEventAnswers(n, kid) forward the next n POST …/events (of kid, or anyone), let the
//                                 relay accept them, then cut the connection before the answer
//
// Counts, per instance (X-Paie-Kid header): request body bytes uploaded and
// the timeline of POST …/events attempts (to check the 100 KB/s limit and the
// Retry-After back-off).
import { createServer, request as httpRequest } from "node:http";
import { connect } from "node:net";
import { setTimeout as sleep } from "node:timers/promises";
import { freePort } from "./harness.mjs";

export async function startProxy(target) {
  let upstream = new URL(target);
  let mode = "pass";
  let latency = 0;
  let retryAfter = 0;
  let dropAnswers = 0;
  let dropSignalKind = "";
  let dropSignalKid = "";
  let droppedSignals = 0;
  let dropKid = "";
  const sockets = new Set();
  const stats = new Map(); // kid → { uploaded, posts: [{ t, status, bytes }] }
  const statFor = (kid) => {
    if (!stats.has(kid)) stats.set(kid, { uploaded: 0, posts: [] });
    return stats.get(kid);
  };

  const server = createServer(async (req, res) => {
    const kid = String(req.headers["x-paie-kid"] || "-");
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = Buffer.concat(chunks);
    if (mode === "down") {
      req.socket.destroy();
      return;
    }
    if (latency) await sleep(latency);
    const isEventPost = req.method === "POST" && /\/events$/.test(req.url.split("?")[0]);
    if (dropSignalKind && req.method === "POST" && /\/signals$/.test(req.url.split("?")[0]) && (!dropSignalKid || dropSignalKid === kid)) {
      let signalKind = "";
      try { signalKind = JSON.parse(body.toString("utf8")).kind || ""; } catch {}
      if (signalKind === dropSignalKind) {
        droppedSignals++;
        res.writeHead(200, { "content-type": "application/json" });
        res.end("{}");
        return;
      }
    }
    const stat = statFor(kid);
    if (isEventPost && retryAfter > 0) {
      stat.posts.push({ t: Date.now(), status: 429, bytes: body.length, retryAfter, injected: true });
      res.writeHead(429, { "content-type": "application/json", "retry-after": String(retryAfter) });
      res.end(JSON.stringify({ error: "rate_limited", message: "débit de synchronisation dépassé", retryAfter }));
      return;
    }
    stat.uploaded += body.length;
    const forward = httpRequest({
      host: upstream.hostname, port: upstream.port, method: req.method, path: req.url,
      headers: { ...req.headers, host: upstream.host, "content-length": String(body.length) },
    }, (upstreamRes) => {
      if (isEventPost && dropAnswers > 0 && (!dropKid || dropKid === kid)) {
        dropAnswers--;
        stat.posts.push({ t: Date.now(), status: upstreamRes.statusCode, bytes: body.length, answerDropped: true });
        upstreamRes.resume();
        upstreamRes.on("end", () => req.socket.destroy());
        return;
      }
      if (isEventPost) stat.posts.push({ t: Date.now(), status: upstreamRes.statusCode, bytes: body.length, retryAfter: Number(upstreamRes.headers["retry-after"] || 0) });
      res.writeHead(upstreamRes.statusCode, upstreamRes.headers);
      upstreamRes.pipe(res);
    });
    forward.on("error", () => {
      if (!res.headersSent) res.writeHead(502, { "content-type": "application/json" });
      res.end(JSON.stringify({ error: "bad_gateway", message: "relais injoignable" }));
    });
    forward.end(body);
  });

  // WebSocket (GET …/ws): raw TCP pass-through after replaying the request head.
  server.on("upgrade", async (req, socket, head) => {
    if (mode === "down") {
      socket.destroy();
      return;
    }
    if (latency) await sleep(latency);
    const upstreamSocket = connect(Number(upstream.port), upstream.hostname, () => {
      const lines = [`${req.method} ${req.url} HTTP/1.1`];
      for (let i = 0; i < req.rawHeaders.length; i += 2) {
        const name = req.rawHeaders[i];
        lines.push(`${name}: ${name.toLowerCase() === "host" ? upstream.host : req.rawHeaders[i + 1]}`);
      }
      upstreamSocket.write(lines.join("\r\n") + "\r\n\r\n");
      if (head?.length) upstreamSocket.write(head);
      socket.pipe(upstreamSocket).pipe(socket);
    });
    for (const s of [socket, upstreamSocket]) {
      sockets.add(s);
      s.on("close", () => sockets.delete(s));
      s.on("error", () => { socket.destroy(); upstreamSocket.destroy(); });
    }
  });
  server.on("connection", (socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
  });

  const port = await freePort();
  await new Promise((resolve) => server.listen(port, "127.0.0.1", resolve));
  const dropAll = () => { for (const s of sockets) s.destroy(); };
  return {
    url: `http://127.0.0.1:${port}`,
    setTarget(url) { upstream = new URL(url); dropAll(); },
    setMode(next) { mode = next; if (next === "down") dropAll(); },
    setLatency(ms) { latency = ms; },
    setRateLimit(seconds) { retryAfter = seconds; },
    dropEventAnswers(count, kid = "") { dropAnswers = count; dropKid = kid; },
    dropSignals(kind, kid = "") { dropSignalKind = kind; dropSignalKid = kid; },
    get droppedSignals() { return droppedSignals; },
    get pendingDrops() { return dropAnswers; },
    stats,
    resetStats() { stats.clear(); },
    async stop() {
      dropAll();
      await new Promise((resolve) => server.close(resolve));
    },
  };
}
