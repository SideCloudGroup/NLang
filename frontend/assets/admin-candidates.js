import { ApiError, element, errorText, request } from "./api.js";

// Candidate acceptance is an ordinary create, so its response may extend the list.
export function candidatePanel(panel, hasExpired, refreshEntries) {
  const list = panel.querySelector("ul");
  const notice = panel.querySelector("[role=status]");
  const rows = new Map();
  let session = new AbortController();

  function reset() {
    session.abort();
    session = new AbortController();
    rows.clear();
    list.replaceChildren();
    notice.textContent = "";
    panel.hidden = true;
  }

  function updateSources(details, candidate) {
    let label = candidate.source_count + " 条来源词条";
    if (candidate.sources.length < candidate.source_count) label += "（展示 " + candidate.sources.length + " 条）";
    const summary = element("summary", "", label);
    const sources = element("ul", "candidate-sources");
    for (const source of candidate.sources) {
      const item = element("li");
      item.append(element("code", "", source.abbr), " · ", source.value);
      sources.append(item);
    }
    details.replaceChildren(summary, sources);
  }

  function addCandidates(candidates) {
    for (const candidate of candidates) {
      const key = JSON.stringify([candidate.abbr, candidate.value]);
      const known = rows.get(key);
      if (known) {
        updateSources(known, candidate);
        continue;
      }
      const row = element("li", "candidate-row");
      const pair = element("p", "candidate-pair");
      pair.append(element("code", "", candidate.abbr), " · ", candidate.value);
      const details = element("details");
      updateSources(details, candidate);
      const accept = element("button", "secondary", "收录");
      accept.type = "button";
      accept.setAttribute("aria-label", "收录 " + candidate.abbr + " · " + candidate.value);
      const error = element("p", "form-message error");
      error.setAttribute("role", "alert");
      accept.addEventListener("click", async () => {
        if (accept.disabled) return;
        accept.disabled = true;
        accept.textContent = "收录中…";
        error.textContent = "";
        try {
          await create(candidate, row);
          accept.textContent = "已收录";
          accept.removeAttribute("aria-label");
        } catch (cause) {
          if (cause.name === "AbortError" || !row.isConnected || hasExpired(cause)) return;
          if (cause instanceof ApiError && cause.status === 409) {
            accept.textContent = "词库已有";
            accept.removeAttribute("aria-label");
            notice.textContent = "词库中已有「" + candidate.abbr + " · " + candidate.value + "」。";
            refreshEntries();
            return;
          }
          accept.disabled = false;
          accept.textContent = "重试收录";
          error.textContent = errorText(cause);
        }
      });
      rows.set(key, details);
      row.append(pair, accept, details, error);
      list.append(row);
    }
  }

  async function create({ abbr, value }, row) {
    const { signal } = session;
    const result = await request("dictionary/create", { body: { abbr, value }, signal });
    signal.throwIfAborted();
    if (row) refreshEntries();
    if (row && !row.isConnected) return;
    if (!row) {
      rows.clear();
      list.replaceChildren();
    }
    const candidates = result.candidates ?? [];
    addCandidates(candidates);
    panel.hidden = false;
    const source = "「" + abbr + " · " + value + "」";
    notice.textContent = candidates.length
      ? source + " 匹配到 " + candidates.length + " 个候选词。"
      : source + " 没有产生候选词。";
  }

  return { create, reset };
}
