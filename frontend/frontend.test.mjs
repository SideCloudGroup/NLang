import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { appendFile, cp, mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { promisify } from "node:util";
import { ApiError, request } from "./assets/api.js";

const read = path => readFile(new URL(path, import.meta.url), "utf8");

test("build versions both pages and their module graphs when only a transitive dependency changes", async t => {
  const root = await mkdtemp(join(tmpdir(), "nlang-assets-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  for (const input of ["build.mjs", "layout.html", "pages", "assets"]) {
    await cp(new URL("./" + input, import.meta.url), join(root, input), { recursive: true });
  }
  const built = path => readFile(join(root, "dist", path), "utf8");
  async function build() {
    await promisify(execFile)(process.execPath, [join(root, "build.mjs")]);
    const admin = await built("admin/index.html");
    const widget = await built("widget/index.html");
    const version = admin.match(/src="\/assets\/([a-f0-9]{64})\/admin\.js"/)?.[1];
    assert.ok(version, "admin page must reference a versioned module");
    const prefix = "/assets/" + version + "/";
    const search = await built("index.html");
    assert.ok(search.includes('src="' + prefix + 'search.js"'));
    assert.ok(widget.includes('src="' + prefix + 'widget.js"'));
    assert.ok(widget.includes('<body class="embed-widget">'));
    for (const html of [admin, search]) assert.ok(html.includes('href="' + prefix + 'styles.css"'));
    assert.ok(widget.includes('href="' + prefix + 'styles.css"'));
    for (const name of ["admin.js", "search.js", "widget.js", "admin-accounts.js", "api.js", "styles.css"]) {
      const original = await readFile(join(root, "assets", name), "utf8");
      assert.equal(await built(prefix + name), original);
      assert.equal(await built("assets/" + name), original, "legacy URL must remain available");
    }
    assert.match(await built(prefix + "admin.js"), /from "\.\/admin-accounts\.js"/);
    assert.match(await built(prefix + "admin-accounts.js"), /from "\.\/api\.js"/);
    return version;
  }
  const first = await build();
  assert.equal(await build(), first, "unchanged source must have a stable URL");
  await appendFile(join(root, "assets", "api.js"), "\n// changed dependency\n");
  assert.notEqual(await build(), first, "updating a leaf must change both pages' module and CSS URLs");
});

test("public and admin pages reference existing controls and assets", async () => {
  const layout = await read("./layout.html");
  for (const page of ["search", "admin", "widget"]) {
    const html = layout.replace("{{content}}", await read("./pages/" + page + ".html"))
      .replace("{{script}}", page);
    const script = await read("./assets/" + page + ".js");
    const ids = [...html.matchAll(/\bid="([^"]+)"/g)].map(match => match[1]);
    assert.equal(new Set(ids).size, ids.length, "duplicate id on " + page);
    for (const match of html.matchAll(/(?:for|aria-labelledby|aria-describedby)="([^"]+)"/g)) {
      for (const id of match[1].split(/\s+/)) assert.ok(ids.includes(id), "missing label target " + id);
    }
    for (const match of script.matchAll(/(?:byId\("|querySelector\("#)([\w-]+)"\)/g)) {
      assert.ok(ids.includes(match[1]), "missing script target " + match[1]);
    }
    for (const match of html.matchAll(/(?:href|src)="(\/assets\/[^"]+)"/g)) {
      assert.ok((await read("." + match[1])).length > 0, "missing static asset " + match[1]);
    }
  }
});

test("embed widget provides the requested search controls", async () => {
  const page = await read("./pages/widget.html");
  assert.match(page, /placeholder="检索缩写\.\.\."/);
  assert.match(page, /id="widget-query"/);
  assert.match(page, /id="widget-form"/);
  assert.match(page, /id="widget-result-content"/);
  assert.match(await read("./assets/widget.js"), /dictionary\/segment/);
});

test("lookup reads the API envelope and sends the session cookie on the same origin", async t => {
  const expected = [{ id: 1, abbr: "n", value: "你" }];
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json({ code: 0, data: expected }));
  assert.deepEqual(await request("dictionary/lookup?abbr=n"), expected);
  const [path, init] = fetch.mock.calls[0].arguments;
  assert.equal(path, "/api/v1/dictionary/lookup?abbr=n");
  assert.equal(init.method, "GET");
  assert.equal(init.credentials, "same-origin");
  assert.equal(init.cache, "no-store");
  assert.equal(init.body, undefined);
});

test("writes send JSON and read a 201 response", async t => {
  const entry = { abbr: "nlk", value: "奶龙king" };
  const fetch = t.mock.method(globalThis, "fetch", async () =>
    Response.json({ code: 0, data: { id: 7, ...entry } }, { status: 201 })
  );
  const result = await request("dictionary/create", { body: entry });
  assert.equal(result.id, 7);
  const [, init] = fetch.mock.calls[0].arguments;
  assert.equal(init.method, "POST");
  assert.equal(init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(init.body), entry);
});

test("preserves authentication error codes and handles a non-JSON server error", async t => {
  const fetch = t.mock.method(globalThis, "fetch", async () =>
    Response.json({ code: 11002, message: "用户名或密码错误" }, { status: 401 })
  );
  await assert.rejects(request("auth/login", { body: {} }), error =>
    error instanceof ApiError && error.status === 401 && error.code === 11002 && error.message === "用户名或密码错误"
  );
  fetch.mock.mockImplementation(async () => new Response("unavailable", { status: 503 }));
  await assert.rejects(request("auth/session"), error =>
    error instanceof ApiError && error.status === 503 && error.message.includes("稍后重试")
  );
});
