import { element, request } from "./api.js";

function derivedRow(word) {
  const row = element("li", "candidate-row");
  const pair = element("p", "candidate-pair");
  pair.append(element("code", "", word.abbr), " · ", word.value);
  const details = element("details");
  let label = word.source_count + " 条来源词条";
  if (word.sources.length < word.source_count) label += "（展示 " + word.sources.length + " 条）";
  const sources = element("ul", "candidate-sources");
  for (const source of word.sources) {
    const item = element("li");
    item.append(element("code", "", source.abbr), " · ", source.value);
    sources.append(item);
  }
  details.append(element("summary", "", label), sources);
  row.append(pair, details);
  return row;
}

export function derivedPanel(panel) {
  const list = panel.querySelector("ul");
  const notice = panel.querySelector("[role=status]");
  let session = new AbortController();

  function reset() {
    session.abort();
    session = new AbortController();
    list.replaceChildren();
    notice.textContent = "";
    panel.hidden = true;
  }

  async function create(entry) {
    const { signal } = session;
    const result = await request("dictionary/create", { body: entry, signal });
    signal.throwIfAborted();
    const words = result.derived ?? [];
    list.replaceChildren(...words.map(derivedRow));
    panel.hidden = words.length === 0;
    notice.textContent = words.length ? "新增「" + result.abbr + " · " + result.value + "」时自动收录了 " + words.length + " 个短词。" : "";
  }

  return { create, reset };
}
