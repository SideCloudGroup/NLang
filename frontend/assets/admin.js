import { ApiError, element, errorText, request } from "./api.js";
import { candidatePanel } from "./admin-candidates.js";
import { setupAccounts } from "./admin-accounts.js";

const byId = id => document.getElementById(id);
const login = byId("login-view");
const manage = byId("manage-view");
const status = byId("admin-status");
const entries = byId("entries-list");
const listMessage = byId("list-message");
const editor = byId("entry-dialog");
const deletion = byId("delete-dialog");
const passwordDialog = byId("password-dialog");
const pageSize = 20;
let page = 0;
let filter = "";
let selected = null;
let listRequest;
let loadingList = false;
let currentUsername = "";

function message(node, text, isError = false) {
  node.textContent = text;
  node.hidden = !text;
  node.classList.toggle("error", isError);
}

function showLogin(reason = "") {
  candidates.reset();
  currentUsername = "";
  if (byId("accounts-dialog").open) byId("accounts-dialog").close();
  listRequest?.abort();
  loadingList = false;
  entries.replaceChildren();
  [editor, deletion, passwordDialog].forEach(dialog => { if (dialog.open) dialog.close(); });
  selected = null;
  login.hidden = false;
  manage.hidden = true;
  status.hidden = true;
  byId("password").value = "";
  message(byId("login-error"), reason, true);
}

function hasExpired(error) {
  if (error instanceof ApiError && error.status === 401 && error.code !== 11002) {
    showLogin("登录已过期，请重新登录。");
    return true;
  }
  return false;
}

function button(text, action, className = "text-button") {
  const node = element("button", className, text);
  node.type = "button";
  node.addEventListener("click", action);
  return node;
}

function entryRow(entry) {
  const row = element("tr", "entry-row");
  const actions = element("div", "row-actions");
  actions.append(
    button("编辑", () => openEditor(entry)),
    button("删除", () => {
      selected = entry;
      byId("delete-target").textContent = "将从词库中删除「" + entry.abbr + "」的释义「" + entry.value + "」。";
      message(byId("delete-error"), "");
      deletion.showModal();
    }, "text-button delete-link")
  );
  for (const content of [element("code", "", entry.abbr), element("p", "", entry.value), actions]) {
    const cell = element("td");
    cell.append(content);
    row.append(cell);
  }
  return row;
}

function entryTable(items) {
  const table = element("table", "entry-table");
  table.setAttribute("aria-labelledby", "entries-title");
  const header = table.createTHead().insertRow();
  for (const label of ["缩写", "释义", "操作"]) {
    const column = element("th", "", label);
    column.scope = "col";
    header.append(column);
  }
  table.createTBody().append(...items.map(entryRow));
  return table;
}

async function loadEntries(feedback = "") {
  listRequest?.abort();
  const controller = new AbortController();
  listRequest = controller;
  loadingList = true;
  entries.setAttribute("aria-busy", "true");
  entries.replaceChildren();
  byId("pager").hidden = true;
  message(listMessage, "正在加载词条…");
  try {
    const params = new URLSearchParams({ q: filter, limit: pageSize, offset: page * pageSize });
    const { items, total } = await request("dictionary/list?" + params, { signal: controller.signal });
    if (controller.signal.aborted) return;
    const lastPage = Math.max(0, Math.ceil(total / pageSize) - 1);
    if (page > lastPage) {
      page = lastPage;
      return loadEntries(feedback);
    }
    if (items.length) entries.replaceChildren(entryTable(items));
    else entries.append(element("p", "empty", filter ? "没有找到匹配的词条。" : "词库还是空的，可以先新增一个词条。"));
    message(listMessage, [feedback, "共 " + total + " 条词条"].filter(Boolean).join(" · "));
    byId("page-number").textContent = "第 " + (page + 1) + " / " + (lastPage + 1) + " 页";
    byId("prev-page").disabled = page === 0;
    byId("next-page").disabled = page === lastPage;
    byId("pager").hidden = lastPage === 0;
  } catch (error) {
    if (controller.signal.aborted || hasExpired(error)) return;
    message(listMessage, errorText(error), true);
    entries.append(button("重新加载", () => loadEntries()));
  } finally {
    if (!controller.signal.aborted) {
      entries.setAttribute("aria-busy", "false");
      loadingList = false;
    }
  }
}

function showManager(user) {
  candidates.reset();
  currentUsername = user.username;
  status.hidden = true;
  login.hidden = true;
  manage.hidden = false;
  byId("signed-in").textContent = "当前管理员 · " + user.username;
  byId("filter").value = "";
  byId("reset-filter").hidden = true;
  filter = "";
  page = 0;
  loadEntries();
}

async function checkSession() {
  status.textContent = "正在检查登录状态…";
  try {
    showManager(await request("auth/session"));
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return showLogin();
    status.replaceChildren(document.createTextNode(errorText(error) + " "), button("重试", checkSession));
  }
}

byId("login-form").addEventListener("submit", async event => {
  event.preventDefault();
  const submit = event.currentTarget.querySelector("[type=submit]");
  if (submit.disabled) return;
  submit.disabled = true;
  message(byId("login-error"), "");
  try {
    const body = { username: byId("username").value.trim(), password: byId("password").value };
    showManager(await request("auth/login", { body }));
    byId("password").value = "";
  } catch (error) {
    message(byId("login-error"), error.status === 401 ? "用户名或密码错误。" : errorText(error), true);
  } finally {
    submit.disabled = false;
  }
});

byId("logout").addEventListener("click", async event => {
  const submit = event.currentTarget;
  submit.disabled = true;
  try {
    await request("auth/logout", { body: {} });
    showLogin();
  } catch (error) {
    if (!hasExpired(error)) message(listMessage, errorText(error), true);
  } finally {
    submit.disabled = false;
  }
});

function applyFilter(value) {
  filter = value.trim();
  page = 0;
  byId("reset-filter").hidden = !filter;
  loadEntries();
}
byId("filter-form").addEventListener("submit", event => {
  event.preventDefault();
  applyFilter(byId("filter").value);
});
byId("reset-filter").addEventListener("click", () => {
  byId("filter").value = "";
  applyFilter("");
});
for (const [id, delta] of [["prev-page", -1], ["next-page", 1]]) {
  byId(id).addEventListener("click", () => {
    if (loadingList) return;
    page += delta;
    loadEntries();
  });
}

function openEditor(entry) {
  selected = entry;
  byId("editor-title").textContent = entry ? "编辑词条" : "新增词条";
  byId("entry-abbr").value = entry?.abbr ?? "";
  byId("entry-value").value = entry?.value ?? "";
  message(byId("entry-error"), "");
  editor.showModal();
  byId("entry-abbr").focus();
}

byId("add-entry").addEventListener("click", () => openEditor(null));
document.querySelectorAll("[data-close]").forEach(node => {
  node.addEventListener("click", () => node.closest("dialog").close());
});

async function saveDialog(dialog, errorNode, action, onSuccess = loadEntries) {
  const buttons = [...dialog.querySelectorAll("button")];
  if (buttons.some(node => node.disabled)) return;
  buttons.forEach(node => { node.disabled = true; });
  const preventClose = event => event.preventDefault();
  dialog.addEventListener("cancel", preventClose);
  message(errorNode, "");
  try {
    const feedback = await action();
    dialog.close();
    onSuccess(feedback);
  } catch (error) {
    if (!hasExpired(error)) message(errorNode, errorText(error), true);
  } finally {
    buttons.forEach(node => { node.disabled = false; });
    dialog.removeEventListener("cancel", preventClose);
  }
}

byId("change-password").addEventListener("click", () => {
  byId("password-form").reset();
  message(byId("password-error"), "");
  passwordDialog.showModal();
});
passwordDialog.addEventListener("close", () => byId("password-form").reset());
byId("password-form").addEventListener("submit", event => {
  event.preventDefault();
  const newPassword = byId("new-password").value;
  const bytes = new TextEncoder().encode(newPassword).length;
  if (bytes < 12 || bytes > 72) {
    message(byId("password-error"), "新密码的 UTF-8 长度须为 12–72 字节。", true);
    return;
  }
  saveDialog(passwordDialog, byId("password-error"), async () => {
    await request("auth/change_password", {
      body: { current_password: byId("current-password").value, new_password: newPassword }
    });
    return "密码已更新，请使用新密码登录。";
  }, reason => {
    showLogin();
    message(byId("login-error"), reason);
  });
});

const candidates = candidatePanel(byId("candidate-panel"), hasExpired, loadEntries);

byId("entry-form").addEventListener("submit", event => {
  event.preventDefault();
  const abbr = byId("entry-abbr").value.trim();
  const value = byId("entry-value").value.trim();
  if (!abbr || !value || [...abbr].length > 128 || [...value].length > 512) {
    message(byId("entry-error"), "请填写缩写（1–128 字符）和释义（1–512 字符）。", true);
    return;
  }
  saveDialog(editor, byId("entry-error"), async () => {
    if (selected) {
      await request("dictionary/update", { body: { id: selected.id, abbr, value } });
      return "已保存更改";
    }
    await candidates.create({ abbr, value });
    return "已新增词条";
  });
});
byId("delete-form").addEventListener("submit", event => {
  event.preventDefault();
  saveDialog(deletion, byId("delete-error"), async () => {
    await request("dictionary/delete", { body: { id: selected.id } });
    return "已删除词条";
  });
});

setupAccounts(() => currentUsername, hasExpired, showLogin);
checkSession();
window.addEventListener("pageshow", event => {
  if (!event.persisted) return;
  login.hidden = true;
  manage.hidden = true;
  status.hidden = false;
  checkSession();
});
