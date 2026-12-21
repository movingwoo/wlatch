// Exercises the shipped binary, reverse proxy configuration and embedded UI on loopback only.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { chmod, copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import http from "node:http";
import https from "node:https";
import net from "node:net";
import { tmpdir } from "node:os";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";

const root = fileURLToPath(new URL("../../", import.meta.url));
const deploy = process.env.WLATCH_TEST_DEPLOY || path.join(root, "deploy");
const frontend = process.argv[2] || "caddy";
if (!["caddy", "nginx"].includes(frontend)) throw Error("Expected caddy or nginx");
const dir = await mkdtemp(path.join(tmpdir(), "wlatch-e2e-"));
const binary = process.env.WLATCH_TEST_BINARY || path.join(dir, "bin", "wlatch");
const db = path.join(dir, "state.db");
const processes = [];
let browser, backend;
const testEnv = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith("WLATCH_")));

async function freePort() {
  const server = net.createServer();
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const port = server.address().port;
  await new Promise(resolve => server.close(resolve));
  return port;
}

function service(command, args) {
  const proc = spawn(command, args, {
    cwd: dir, stdio: ["ignore", "ignore", "pipe"],
    env: { ...testEnv, XDG_DATA_HOME: dir, XDG_CONFIG_HOME: dir },
  });
  const child = { proc, logs: "", error: null };
  child.ended = new Promise(resolve => {
    proc.once("error", err => { child.error = err; resolve(); });
    proc.once("exit", resolve);
  });
  proc.stderr.on("data", data => { child.logs += data; });
  processes.push(child);
  return child;
}

async function stop(child) {
  if (child.proc.exitCode === null && child.proc.signalCode === null) child.proc.kill("SIGTERM");
  await child.ended;
}

async function ready(child, probe) {
  for (let attempt = 0; attempt < 150; attempt++) {
    if (child.error) throw child.error;
    if (child.proc.exitCode !== null || child.proc.signalCode !== null) throw Error(child.logs);
    try { if (await probe()) return; } catch { /* listening or provisioning a test certificate */ }
    await delay(100);
  }
  throw Error("Service startup timed out. " + child.logs);
}

function request(url, headers = {}, method = "GET", body = "") {
  const u = new URL(url);
  const secure = u.protocol === "https:";
  return new Promise((resolve, reject) => {
    const req = (secure ? https : http).request({
      hostname: "127.0.0.1", port: u.port, method, path: u.pathname + u.search,
      servername: u.hostname, rejectUnauthorized: false, agent: false, headers: { Host: u.host, ...headers },
    }, res => {
      let data = "";
      res.setEncoding("utf8").on("data", chunk => { data += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, data }));
    });
    req.on("error", reject).end(body);
  });
}

function cli(...args) {
  const result = execFileSync(binary, ["--config", path.join(dir, "config.json"), ...args],
    { cwd: dir, env: testEnv, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  return result.trim();
}

async function startProxy(gatePort, tlsPort, backendPort) {
  const addr = (text) => text.replaceAll("127.0.0.1:9000", "127.0.0.1:" + gatePort)
    .replace(/127\.0\.0\.1:808[01]/g, "127.0.0.1:" + backendPort);
  if (frontend === "caddy") {
    const snippet = await readFile(path.join(deploy, "caddy/latch.caddy"), "utf8");
    const sites = await readFile(path.join(deploy, "caddy/Caddyfile"), "utf8");
    const spa = (await readFile(path.join(deploy, "caddy/spa.Caddyfile"), "utf8"))
      .replace("import latch.caddy", "").replace("/srv/spa", JSON.stringify(path.join(dir, "www")));
    const config = "{\n admin off\n auto_https disable_redirects\n skip_install_trust\n default_bind 127.0.0.1\n}\n" +
      (sites.replace("import latch.caddy", snippet) + spa).replaceAll("example.com {", "example.test:" + tlsPort + " {\n tls internal");
    await writeFile(path.join(dir, "Caddyfile"), addr(config));
    return service(process.env.CADDY_BIN || "caddy", ["run", "--config", "Caddyfile"]);
  }
  const src = path.join(deploy, "nginx");
  await mkdir(path.join(dir, "wlatch"));
  for (const file of ["backend-headers.conf", "error-pages.conf", "security-headers.conf"]) {
    await copyFile(path.join(src, file), path.join(dir, "wlatch", file));
  }
  await writeFile(path.join(dir, "wlatch/latch.conf"), addr(await readFile(path.join(src, "latch.conf"), "utf8")));
  execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=example.test",
    "-keyout", "key.pem", "-out", "cert.pem"], { cwd: dir, stdio: "ignore" });
  const site = (await readFile(path.join(src, "site.conf"), "utf8")).replace("listen 443", "listen 127.0.0.1:" + tlsPort)
    .replaceAll("example.com", "example.test").replace("/etc/letsencrypt/live/example.test/fullchain.pem", "cert.pem")
    .replace("/etc/letsencrypt/live/example.test/privkey.pem", "key.pem")
    .replace("location /api/ {", `location /api/ {
        include wlatch/backend-headers.conf;
        proxy_set_header X-Request-ID $request_id;
        error_page 404 /errors/404.html;
        include wlatch/error-pages.conf;`)
    .replace("location / {", `location /private/ {
        root "${dir}/www";
        error_page 404 /errors/404.html;
        include wlatch/error-pages.conf;
    }
    location = /errors/404.html { internal; root "${dir}/www"; }
    location / {`);
  const config = `daemon off;
worker_processes 1;
pid nginx.pid;
error_log stderr;
events { worker_connections 128; }
http {
  access_log off;
  client_body_temp_path client_temp;
  proxy_temp_path proxy_temp;
  fastcgi_temp_path fastcgi_temp;
  uwsgi_temp_path uwsgi_temp;
  scgi_temp_path scgi_temp;
  ${addr(site)}
}`;
  await writeFile(path.join(dir, "nginx.conf"), config);
  const nginx = process.env.NGINX_BIN || "nginx";
  const args = ["-p", dir + "/", "-c", "nginx.conf"];
  execFileSync(nginx, [...args, "-t"], { cwd: dir, stdio: ["ignore", "pipe", "pipe"] });
  return service(nginx, args);
}

async function checkConcurrentTabs(context, first, client, authenticator, authenticatorId, origin) {
  const second = await context.newPage();
  const secondClient = await context.newCDPSession(second);
  await secondClient.send("WebAuthn.enable");
  const device = await secondClient.send("WebAuthn.addVirtualAuthenticator", authenticator);
  const { credentials } = await client.send("WebAuthn.getCredentials", { authenticatorId });
  await secondClient.send("WebAuthn.addCredential", { authenticatorId: device.authenticatorId, credential: credentials[0] });
  async function finishInReverse(mode, starts, destinations) {
    const finishURL = "**/_auth/" + mode + "/finish";
    const register = mode === "register";
    const button = { name: register ? "패스키 등록하기" : "패스키로 로그인" };
    let releaseFirst;
    const holdFirst = new Promise(resolve => { releaseFirst = resolve; });
    await Promise.all([first.goto(starts[0]), second.goto(starts[1])]);
    await first.route(finishURL, async route => {
      await holdFirst;
      await route.continue();
    });
    try {
      await first.bringToFront();
      const pending = first.waitForRequest(finishURL);
      await first.getByRole("button", button).click();
      const held = await pending;
      const selector = held.headers()["x-wlatch-ceremony"];
      assert.ok(selector);
      // A separate cookie jar cannot consume the first tab's ceremony.
      const outside = await request(held.url(), { Origin: origin, "X-WLatch-Ceremony": selector }, "POST", "{}");
      assert.equal(outside.status, register ? 403 : 401);
      await second.bringToFront();
      await second.getByRole("button", button).click();
      await second.waitForURL(destinations[1]);
      releaseFirst();
      await first.waitForURL(destinations[0]);
    } finally {
      releaseFirst();
      await first.unroute(finishURL);
    }
  }
  try {
    const login = origin + "/_auth/login";
    await finishInReverse("login", [login + "?rd=/tab-one", login + "?rd=/tab-two"], [origin + "/tab-one", origin + "/tab-two"]);
    const invites = ["tab-one", "tab-two"].map(name => cli("invite", "--name", name));
    await finishInReverse("register", invites, [login, login]);
    const users = cli("users");
    assert.match(users, /tab-one/);
    assert.match(users, /tab-two/);
  } finally {
    await second.close();
  }
}

try {
  await mkdir(path.join(dir, "www/private"), { recursive: true });
  await mkdir(path.join(dir, "www/errors"));
  await writeFile(path.join(dir, "www/private/report.html"), "private report");
  await writeFile(path.join(dir, "www/errors/404.html"), "local error page");
  await writeFile(path.join(dir, "www/index.html"), "<title>protected SPA</title>");
  let hits = 0;
  backend = http.createServer((req, res) => {
    hits++;
    if (req.url === "/status/401" || req.url === "/status/500") {
      res.writeHead(Number(req.url.slice(-3))).end("backend");
      return;
    }
    if (req.url === "/api/headers") {
      res.end(JSON.stringify({ host: req.headersDistinct.host, user: req.headers["auth-user"], requestID: req.headers["x-request-id"] }));
      return;
    }
    if (req.method === "POST") {
      let body = "";
      req.setEncoding("utf8").on("data", chunk => { body += chunk; });
      req.on("end", () => res.end(body));
      return;
    }
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ user: req.headers["auth-user"], cookie: req.headers.cookie || undefined,
      helper: req.headers["x-wlatch-backend-cookie"], path: req.url }));
  });
  backend.listen(0, "127.0.0.1");
  await once(backend, "listening");
  const backendPort = backend.address().port;
  const gatePort = await freePort(), tlsPort = await freePort();
  const origin = "https://example.test:" + tlsPort, sibling = "https://app.example.test:" + tlsPort;
  const spa = "https://spa.example.test:" + tlsPort;
  if (!process.env.WLATCH_TEST_BINARY) {
    await mkdir(path.dirname(binary));
    execFileSync("go", ["build", "-o", binary, "./cmd/wlatch"], { cwd: root });
  }
  await writeFile(path.join(dir, "config.json"), JSON.stringify({
    rp_id: "example.test", rp_name: "W-Latch", origins: [origin, sibling, spa], registration_origin: origin,
    listen: "127.0.0.1:" + gatePort, db_path: db, ratelimit: { begins: 100 },
  }));
  const gate = service(binary, ["--config", "config.json", "serve"]);
  await ready(gate, async () => (await request("http://127.0.0.1:" + gatePort + "/_auth/healthz")).status === 200);
  const proxy = await startProxy(gatePort, tlsPort, backendPort);
  await ready(proxy, async () => (await request(origin + "/_auth/login")).status === 200);
  for (const site of [origin, sibling]) {
    for (const url of ["/", "/api/item", "/private/report.html", "/nested/path?q=pass", "/app?proxy=nginx&next=%2Fhome"]) {
      const html = await request(site + url, { Accept: "text/html" });
      assert.equal(html.status, 302);
      assert.equal(new URL(html.headers.location, site).searchParams.get("rd"), url);
      const denied = await request(site + url, { "Auth-User": "untrusted" });
      assert.equal(denied.status, 401);
      if (frontend === "nginx") {
        for (const result of [html, denied]) {
          assert.equal(result.headers["strict-transport-security"], "max-age=31536000");
          assert.equal(result.headers["cache-control"], "no-store");
        }
      }
      assert.equal((await request(site + url, { Accept: "text/html" }, "POST")).status, 401);
    }
    for (const url of ["/_auth/verify", "/_auth/healthz"]) assert.equal((await request(site + url)).status, 404);
  }
  assert.equal(hits, 0);
  const registerPost = (token) => request(origin + "/_auth/register/begin", { Origin: origin }, "POST", JSON.stringify({ token }));
  const loginProbe = await request(origin + "/_auth/login/begin", { Origin: origin }, "POST", "{}");
  assert.equal(loginProbe.status, 200);
  const secretSamples = [JSON.parse(loginProbe.data).publicKey.challenge,
    loginProbe.headers["set-cookie"][0].split(";")[0].split("=")[1]];
  const superseded = cli("init");
  const link = cli("init", "--name", "테스트");
  assert.equal((await registerPost(new URL(superseded).hash.slice(1))).status, 403);

  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_BIN || undefined, args: [
    "--no-proxy-server", "--ignore-certificate-errors",
    "--host-resolver-rules=MAP example.test 127.0.0.1, MAP app.example.test 127.0.0.1, MAP spa.example.test 127.0.0.1",
  ] });
  const context = await browser.newContext({ ignoreHTTPSErrors: true });
  const page = await context.newPage();
  const client = await context.newCDPSession(page);
  await client.send("WebAuthn.enable");
  const authenticator = { options: {
    protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true,
    isUserVerified: true, automaticPresenceSimulation: true, defaultBackupEligibility: true, defaultBackupState: true,
  } };
  const { authenticatorId } = await client.send("WebAuthn.addVirtualAuthenticator", authenticator);
  await page.goto(link);
  await page.waitForFunction(() => location.hash === "");
  assert.equal(page.url(), origin + "/_auth/register");
  const created = page.waitForResponse(r => r.url().endsWith("/register/finish"));
  await page.getByRole("button", { name: "패스키 등록하기" }).click();
  assert.equal((await created).status(), 200);
  await page.waitForURL(origin + "/_auth/login");
  assert.equal((await context.cookies()).some(c => c.name === "__Host-wlatch-session"), false);
  assert.equal((await registerPost(new URL(link).hash.slice(1))).status, 403);
  assert.match(cli("users"), /테스트/);
  assert.throws(() => cli("init"));
  const rd = "/nested/original?one=1&two=2";
  await page.goto(origin + rd + "#/settings");
  assert.equal(new URL(page.url()).searchParams.get("rd"), rd);

  // Chromium can exercise the server's mandatory user-verification policy.
  await client.send("WebAuthn.setResponseOverrideBits", { authenticatorId, isBadUV: true });
  const rejected = page.waitForResponse(r => r.url().endsWith("/login/finish"));
  await page.getByRole("button", { name: "패스키로 로그인" }).click();
  assert.equal((await rejected).status(), 401);
  await client.send("WebAuthn.setResponseOverrideBits", { authenticatorId });

  async function login(expected) {
    const finish = page.waitForResponse(r => r.url().endsWith("/login/finish"));
    await page.getByRole("button", { name: "패스키로 로그인" }).click();
    assert.equal((await finish).status(), 200);
    await page.waitForURL(expected);
  }
  await login(origin + rd + "#/settings");
  const session = (await context.cookies(origin)).find(c => c.name === "__Host-wlatch-session");
  assert.ok(session && session.secure && session.httpOnly && session.sameSite === "Lax" && session.path === "/");
  const appCookies = String.raw`color=blue; prefs="a\054b\"c"; __Host-session=app-owned; app=kept`;
  const proof = loginProbe.headers["set-cookie"][0].split(";")[0];
  const headers = { Cookie: "__Host-wlatch-session=" + session.value + "; " + proof + "; " + appCookies,
    "Auth-User": "untrusted", "X-WLatch-Backend-Cookie": "untrusted-cookie" };
  const accepted = await request(origin + "/resource", headers);
  assert.equal(accepted.status, 200);
  assert.deepEqual(JSON.parse(accepted.data), { user: "1", cookie: appCookies, path: "/resource" });
  assert.equal((await request(origin + "/api/item", headers, "POST", "application payload")).data, "application payload");
  if (frontend === "nginx") {
    const received = JSON.parse((await request(origin + "/api/headers", headers)).data);
    assert.deepEqual(received.host, [new URL(origin).host]);
    assert.equal(received.user, "1");
    assert.match(received.requestID, /^[0-9a-f]{32}$/);
    assert.equal((await request(origin + "/private/report.html", headers)).data, "private report");
    const missing = await request(origin + "/private/missing.html", headers);
    assert.equal(missing.status, 404);
    assert.equal(missing.data, "local error page");
  } else {
    await page.goto(spa + "/#/settings");
    assert.equal(await page.locator("body").getAttribute("data-mode"), "login");
    await login(spa + "/#/settings");
    assert.equal(await page.title(), "protected SPA");
    await page.goto(spa + "/nested/client/route");
    assert.equal(await page.title(), "protected SPA");
  }
  for (const status of [401, 500]) {
    const upstream = await request(origin + "/status/" + status, headers);
    assert.equal(upstream.status, status);
    assert.equal(upstream.data, "backend");
  }
  assert.equal((await request(sibling + "/api/item", headers)).status, 401);
  await page.goto(sibling + "/api/item");
  await login(sibling + "/api/item");
  const second = (await context.cookies(sibling)).find(c => c.name === "__Host-wlatch-session");
  assert.ok(second && second.value !== session.value);
  assert.equal((await request(origin + "/_auth/logout", { ...headers, Origin: sibling }, "POST")).status, 403);
  assert.equal((await request(origin + "/resource", headers)).status, 200);
  assert.equal((await request(origin + "/_auth/logout", { ...headers, Origin: origin }, "POST")).status, 204);
  assert.equal((await request(origin + "/resource", headers)).status, 401);
  const active = { Cookie: "__Host-wlatch-session=" + second.value };
  const onlyGateCookie = await request(sibling + "/api/item", active);
  assert.equal(onlyGateCookie.status, 200);
  assert.deepEqual(JSON.parse(onlyGateCookie.data), { user: "1", path: "/api/item" });

  await chmod(db, 0);
  assert.equal((await request(sibling + "/api/item", active)).status, 503);
  await chmod(db, 0o600);
  cli("user", "disable", "1");
  assert.equal((await request(sibling + "/api/item", active)).status, 401);
  cli("user", "enable", "1");
  assert.equal((await request(sibling + "/api/item", active)).status, 401);
  await page.goto(sibling + "/api/item");
  await login(sibling + "/api/item");
  const beforeDelete = (await context.cookies(sibling)).find(c => c.name === "__Host-wlatch-session");
  assert.match(cli("passkeys", "--user", "1"), /LAST_USED/);
  cli("passkey", "rename", "1", "Office key");
  assert.match(cli("passkeys", "--user", "1"), /Office key/);
  assert.equal((await request(sibling + "/api/item", { Cookie: "__Host-wlatch-session=" + beforeDelete.value })).status, 200);
  cli("passkey", "delete", "1");
  assert.equal((await request(sibling + "/api/item", { Cookie: "__Host-wlatch-session=" + beforeDelete.value })).status, 401);
  // Enroll a replacement on a second authenticator using the older browser JSON APIs.
  await client.send("WebAuthn.removeVirtualAuthenticator", { authenticatorId });
  const replacement = await client.send("WebAuthn.addVirtualAuthenticator", authenticator);
  await page.addInitScript(() => {
    delete PublicKeyCredential.parseCreationOptionsFromJSON;
    delete PublicKeyCredential.parseRequestOptionsFromJSON;
    delete PublicKeyCredential.prototype.toJSON;
  });
  const recovery = cli("invite", "--user", "1");
  await page.goto(recovery);
  await page.getByRole("button", { name: "패스키 등록하기" }).click();
  await page.waitForURL(origin + "/_auth/login");
  await page.goto(origin + "/recovered");
  await login(origin + "/recovered");
  assert.equal(cli("users").split("\n").length, 2);
  assert.equal(cli("passkeys", "--user", "1").split("\n").length, 2);
  await checkConcurrentTabs(context, page, client, authenticator, replacement.authenticatorId, origin);
  const beforeStop = hits;
  await stop(gate);
  const stopped = await request(origin + "/api/item", headers);
  if (frontend === "nginx") {
    assert.equal(stopped.status, 503);
    assert.equal(stopped.headers["strict-transport-security"], "max-age=31536000");
    assert.equal(stopped.headers["cache-control"], "no-store");
  } else {
    assert.ok(stopped.status >= 500);
  }
  assert.equal(hits, beforeStop);
  const audit = gate.logs + proxy.logs;
  for (const raw of [...secretSamples, new URL(link).hash.slice(1), new URL(recovery).hash.slice(1), session.value, second.value]) assert.ok(!audit.includes(raw));
  for (const event of ["login.success", "login.failure", "session.host_mismatch", "invite.used", "credential.registered"]) {
    assert.ok(gate.logs.includes('"msg":"' + event + '"'), event);
  }
  console.log("PASS: " + frontend + " routes, WebAuthn registration and UV login, host binding, proxy headers, revocation, key recovery and fail-closed behavior");
} finally {
  await browser?.close();
  for (const child of processes.reverse()) await stop(child);
  if (backend) await new Promise(resolve => backend.close(resolve));
  await rm(dir, { recursive: true, force: true });
}
