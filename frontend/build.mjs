import { cp, mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(fileURLToPath(import.meta.url));
const output = join(root, "dist");
const layout = await readFile(join(root, "layout.html"), "utf8");
const pages = [
  { file: "search", directory: "", title: "缩写查询" },
  { file: "admin", directory: "admin", title: "管理后台" }
];

await cp(join(root, "assets"), join(output, "assets"), { recursive: true });
for (const page of pages) {
  const content = await readFile(join(root, "pages", page.file + ".html"), "utf8");
  const html = layout
    .replace("{{title}}", page.title)
    .replace("{{script}}", page.file)
    .replace("{{search-current}}", page.file === "search" ? 'aria-current="page"' : "")
    .replace("{{admin-current}}", page.file === "admin" ? 'aria-current="page"' : "")
    .replace("{{content}}", () => content);
  const directory = join(output, page.directory);
  await mkdir(directory, { recursive: true });
  await writeFile(join(directory, "index.html"), html);
}
