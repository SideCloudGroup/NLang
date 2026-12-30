import { element, errorText, request } from "./api.js";

const form = document.querySelector("#widget-form");
const input = document.querySelector("#widget-query");
const results = document.querySelector("#widget-results");
const summary = document.querySelector("#widget-summary");
const content = document.querySelector("#widget-result-content");
let active;

function renderResults({ candidates, truncated }) {
  const fragment = document.createDocumentFragment();
  let combination = 0;
  for (const { pairs } of candidates) {
    const group = element("article", "result-group");
    group.append(element("h3", "", pairs.length === 1 ? "精确释义" : "组合 " + (++combination)));
    const tokens = element("ol", "token-list");
    for (const { token, values } of pairs) {
      const item = element("li", "token");
      const meanings = element("ul", "meanings");
      for (const meaning of values) meanings.append(element("li", "", meaning));
      item.append(element("code", "", token), meanings);
      tokens.append(item);
    }
    group.append(tokens);
    fragment.append(group);
  }
  if (truncated) fragment.append(element("p", "notice", "结果较多，仅展示部分匹配。"));
  if (candidates.length === 0) fragment.append(element("p", "empty widget-empty", "词库中没有能完整匹配这段输入的词条。"));
  content.replaceChildren(fragment);
  summary.textContent = "已显示 " + candidates.length + " 种匹配";
}

async function lookup(query) {
  active?.abort();
  const controller = new AbortController();
  active = controller;
  if (!query) {
    summary.textContent = "";
    content.replaceChildren(element("p", "empty widget-empty", "输入缩写后查看匹配结果。"));
    results.setAttribute("aria-busy", "false");
    return;
  }
  if ([...query].length > 128) {
    summary.textContent = "输入过长";
    content.replaceChildren(element("p", "notice error", "每次最多查询 128 个字符。"));
    results.setAttribute("aria-busy", "false");
    return;
  }
  results.setAttribute("aria-busy", "true");
  summary.textContent = "查询中…";
  content.replaceChildren();
  try {
    const response = await request("dictionary/segment", { body: { text: query }, signal: controller.signal });
    if (!controller.signal.aborted) renderResults(response);
  } catch (error) {
    if (controller.signal.aborted) return;
    summary.textContent = "查询失败";
    content.replaceChildren(element("p", "notice error", errorText(error)));
  } finally {
    if (!controller.signal.aborted) results.setAttribute("aria-busy", "false");
  }
}

form.addEventListener("submit", event => {
  event.preventDefault();
  const query = input.value.trim();
  if (!query) {
    input.setCustomValidity("请输入需要查询的缩写。");
    input.reportValidity();
    return;
  }
  lookup(query);
});
input.addEventListener("input", () => input.setCustomValidity(""));
