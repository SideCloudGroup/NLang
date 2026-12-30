import { createHash } from "node:crypto";
import { mkdir, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(fileURLToPath(import.meta.url));
const output = join(root, "dist");
const layout = await readFile(join(root, "layout.html"), "utf8");
const pages = [
  { file: "search", directory: "", title: "缩写查询", bodyClass: "" },
  { file: "admin", directory: "admin", title: "管理后台", bodyClass: "" },
  { file: "widget", directory: "widget", title: "缩写检索", bodyClass: "embed-widget" }
];

const assetRoot = join(root, "assets");
const paths = (await readdir(assetRoot, { recursive: true, withFileTypes: true }))
  .filter(entry => entry.isFile())
  .map(entry => relative(assetRoot, join(entry.parentPath, entry.name)).split(sep).join("/"))
  .sort();
const files = await Promise.all(paths.map(async path => ({ path, bytes: await readFile(join(assetRoot, path)) })));
const hash = createHash("sha256");
for (const { path, bytes } of files) {
  hash.update(path).update("\0").update(createHash("sha256").update(bytes).digest());
}
// Relative imports and CSS URLs resolve inside the same content-addressed tree.
const version = hash.digest("hex");
const assets = join(output, "assets");
await rm(assets, { recursive: true, force: true });
for (const { path, bytes } of files) {
  // Keep the original URLs for clients still using an unversioned page.
  for (const target of [join(assets, path), join(assets, version, path)]) {
    await mkdir(dirname(target), { recursive: true });
    await writeFile(target, bytes);
  }
}
for (const page of pages) {
  const content = await readFile(join(root, "pages", page.file + ".html"), "utf8");
  const html = layout
    .replace("{{title}}", page.title)
    .replace("{{script}}", page.file)
    .replace("{{body-class}}", page.bodyClass)
    .replace("{{search-current}}", page.file === "search" ? 'aria-current="page"' : "")
    .replace("{{admin-current}}", page.file === "admin" ? 'aria-current="page"' : "")
    .replace("{{content}}", () => content)
    .replaceAll('="/assets/', `="/assets/${version}/`);
  const directory = join(output, page.directory);
  await mkdir(directory, { recursive: true });
  await writeFile(join(directory, "index.html"), html);
}
