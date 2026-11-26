import assert from "node:assert/strict";

// Run against the freshly bootstrapped instance on the CI database network.
const base = new URL(process.env.NLANG_SMOKE_URL);
async function request(path, body, credentials) {
  const headers = new Headers(credentials);
  if (body) headers.set("Content-Type", "application/json");
  return fetch(new URL(path, base), {
    method: body ? "POST" : "GET",
    body: body ? JSON.stringify(body) : undefined,
    headers,
    signal: AbortSignal.timeout(5000)
  });
}

for (const path of ["/healthz", "/readyz", "/", "/admin/"]) {
  const response = await request(path);
  assert.equal(response.status, 200, path);
  if (path === "/" || path === "/admin/") {
    assert.match(response.headers.get("content-type"), /text\/html/);
    assert.equal(response.headers.get("cache-control"), "no-cache");
    const html = await response.text();
    assert.match(html, /NLang/i);
    const entry = html.match(/src="(\/assets\/[^/"]+\/[^/"]+\.js)"/);
    assert.ok(entry, "page must load a versioned script");
    assert.equal((await request(entry[1])).status, 200);
  }
}

const auth = "/api/v1/auth/";
const dictionary = "/api/v1/dictionary/";
assert.equal((await request(auth + "session")).status, 401);
const login = await request(auth + "login", { username: "admin", password: process.env.NLANG_ADMIN_PASSWORD });
assert.equal(login.status, 200);
const setCookie = login.headers.get("set-cookie");
assert.match(setCookie, /httponly/i);
const cookie = { Cookie: setCookie.split(";")[0] };
assert.equal((await request(auth + "session", undefined, cookie)).status, 200);

const words = [["n", "你"], ["sbs", "是不是"], ["nlk", "奶龙king"]];
for (const [abbr, value] of words) {
  const created = await request(dictionary + "create", { abbr, value }, cookie);
  assert.equal(created.status, 201);
}
const query = { text: "nsbsnlk" };
const response = await request(dictionary + "segment", query);
assert.equal(response.status, 200);
const { data } = await response.json();
const pairs = words.map(([token, value]) => ({ token, values: [value] }));
assert.deepEqual(data.candidates, [{ pairs }]);

async function callTool(name, args, token) {
  const headers = {
    "Content-Type": "application/json",
    "Accept": "application/json, text/event-stream",
    "MCP-Protocol-Version": "2025-11-25"
  };
  if (token) headers.Authorization = "Bearer " + token;
  return fetch(new URL("/mcp", base), {
    method: "POST",
    headers,
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }),
    signal: AbortSignal.timeout(5000)
  });
}
const mcp = await callTool("segment", query);
assert.equal(mcp.status, 200);
assert.deepEqual((await mcp.json()).result.structuredContent, data);
const tokenLogin = await request(auth + "token", { username: "admin", password: process.env.NLANG_ADMIN_PASSWORD });
assert.equal(tokenLogin.status, 200);
const { data: { token } } = await tokenLogin.json();
const first = await request(dictionary + "create", { abbr: "zzdxl", value: "这种的想了" }, cookie);
assert.equal(first.status, 201);
const second = await callTool("create_entry", { abbr: "zzdmb", value: "这真得买吧" }, token);
const saved = (await second.json()).result.structuredContent;
assert.deepEqual(saved.derived.map(({ abbr, value, source_count }) => [abbr, value, source_count]), [["z", "这", 2]]);
assert.deepEqual(saved.derived[0].sources.map(s => s.abbr).sort(), ["zzdmb", "zzdxl"]);
const lookup = async abbr => (await (await request(dictionary + "lookup?abbr=" + abbr)).json()).data;
assert.deepEqual((await lookup("z")).map(row => row.value), ["这"]);

// Plain HTTP callers get the same writes without a browser or a confirmation request.
for (const [abbr, value] of [["hbd", "湖北东"], ["hbn", "湖北南"]]) {
  assert.equal((await request(dictionary + "create", { abbr, value }, cookie)).status, 201);
}
assert.deepEqual((await lookup("hb")).map(row => row.value), ["湖北"]);

const admins = "/api/v1/admins";
const colleague = { username: "editor", password: "integration-test-password" };
assert.equal((await request(admins)).status, 401);
assert.equal((await request(admins + "/create", colleague, cookie)).status, 201);
const issued = await request(auth + "token", colleague);
assert.equal(issued.status, 200);
const editor = { Authorization: "Bearer " + (await issued.json()).data.token };
assert.deepEqual((await (await request(admins, undefined, editor)).json()).data.map(a => a.username).sort(), ["admin", "editor"]);
assert.equal((await request(admins + "/create", { ...colleague, username: "another" }, editor)).status, 201);
assert.equal((await request(admins + "/delete", { username: "another" }, editor)).status, 200);
assert.equal((await request(admins + "/delete", { username: "editor" }, cookie)).status, 200);
assert.equal((await request(auth + "session", undefined, editor)).status, 401);
const created = await callTool("create_entry", { abbr: "ci", value: "持续集成" }, token);
assert.equal(created.status, 200);
const { result: { structuredContent: entry } } = await created.json();
assert.equal(entry.abbr, "ci");
const removed = await callTool("delete_entry", { id: entry.id }, token);
assert.equal(removed.status, 200);
assert.deepEqual((await removed.json()).result.structuredContent, { id: entry.id });
assert.equal((await request(auth + "logout", {}, { Authorization: "Bearer " + token })).status, 200);
assert.equal((await callTool("lookup", { abbr: "n" }, token)).status, 401);
assert.equal((await request(auth + "logout", {}, cookie)).status, 200);
assert.equal((await request(auth + "session", undefined, cookie)).status, 401);
console.log("Verified embedded pages, health probes, admin login, dictionary and MCP segmentation, and logout.");
