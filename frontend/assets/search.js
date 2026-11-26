import { element, errorText, request } from "./api.js";

const form = document.querySelector("#lookup-form");
const input = document.querySelector("#query");
const results = document.querySelector("#results");
const summary = document.querySelector("#result-summary");
const content = document.querySelector("#result-content");
const empty = content.firstElementChild.cloneNode(true);
let active;

function appendMeaningsControl(item, meanings, token, initialCount) {
  const more = element("button", "text-button", "查看完整释义");
  const feedback = element("span", "small-meta");
  const signal = active.signal;
  let offset = initialCount;
  more.type = "button";
  feedback.setAttribute("role", "status");
  more.addEventListener("click", async () => {
    more.disabled = true;
    feedback.textContent = "加载中…";
    const count = 50;
    try {
      const params = new URLSearchParams({ abbr: token, offset, limit: count + 1 });
      const entries = await request("dictionary/lookup?" + params, { signal });
      const page = entries.slice(0, count);
      meanings.append(...page.map(entry => element("li", "", entry.value)));
      offset += page.length;
      more.hidden = entries.length <= count;
      more.textContent = "加载更多释义";
      feedback.textContent = (more.hidden ? "共 " : "已显示 ") + offset + " 条释义";
    } catch (error) {
      if (!signal.aborted) feedback.textContent = errorText(error);
    } finally {
      more.disabled = false;
    }
  });
  item.append(more, feedback);
}

function renderResults({ candidates, truncated }) {
  const fragment = document.createDocumentFragment();
  let combination = 0;
  for (const { pairs } of candidates) {
    const group = element("article", "result-group");
    const label = pairs.length === 1 ? "精确释义" : "组合 " + (++combination);
    group.append(element("h3", "", label));
    const tokens = element("ol", "token-list");
    for (const { token, values } of pairs) {
      const item = element("li", "token");
      const meanings = element("ul", "meanings");
      for (const meaning of values) meanings.append(element("li", "", meaning));
      item.append(element("code", "", token), meanings);
      // The segment API includes at most 16 meanings per token.
      if (truncated && values.length >= 16) appendMeaningsControl(item, meanings, token, values.length);
      tokens.append(item);
    }
    group.append(tokens);
    fragment.append(group);
  }
  if (truncated) fragment.append(element("p", "notice", "结果较多，仅展示部分拆分或释义。"));
  if (candidates.length === 0) fragment.append(element("p", "empty", "词库中没有能完整匹配这段输入的词条。"));
  content.replaceChildren(fragment);
  summary.textContent = "已显示 " + candidates.length + " 种匹配";
}

async function lookup(query) {
  active?.abort();
  const controller = new AbortController();
  active = controller;
  if (!query) {
    summary.textContent = "";
    content.replaceChildren(empty.cloneNode(true));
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

function readLocation() {
  const query = new URLSearchParams(location.search).get("q") ?? "";
  input.value = query;
  lookup(query.trim());
}

form.addEventListener("submit", event => {
  event.preventDefault();
  const query = input.value.trim();
  if (!query) {
    input.setCustomValidity("请输入需要查询的缩写。");
    input.reportValidity();
    return;
  }
  const url = new URL(location.href);
  if (url.searchParams.get("q") !== query) {
    url.searchParams.set("q", query);
    history.pushState(null, "", url);
  }
  lookup(query);
});
input.addEventListener("input", () => input.setCustomValidity(""));
window.addEventListener("popstate", readLocation);
readLocation();
