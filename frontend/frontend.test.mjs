import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { ApiError, request } from "./assets/api.js";

const read = path => readFile(new URL(path, import.meta.url), "utf8");

test("public and admin pages reference existing controls and assets", async () => {
  const layout = await read("./layout.html");
  for (const page of ["search", "admin"]) {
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
