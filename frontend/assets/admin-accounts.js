import { element, errorText, request } from "./api.js";

export function setupAccounts(currentUser, hasExpired, showLogin) {
  const dialog = document.getElementById("accounts-dialog");
  const list = document.getElementById("accounts-list");
  const status = document.getElementById("accounts-status");
  const form = document.getElementById("account-create-form");
  let session;

  function message(text, error = false) {
    status.textContent = text;
    status.classList.toggle("error", error);
  }

  async function refresh(signal, feedback = "") {
    const accounts = await request("admins", { signal });
    if (signal.aborted) return;
    list.replaceChildren();
    for (const { username } of accounts) {
      const row = element("li");
      const self = username === currentUser();
      const remove = element("button", "text-button delete-link", "删除");
      remove.type = "button";
      remove.disabled = accounts.length === 1;
      remove.setAttribute("aria-label", "删除管理员 " + username);
      remove.addEventListener("click", () => {
        if (busy || signal.aborted) return;
        const prompt = self ? "删除当前账号并退出登录？" : "删除管理员「" + username + "」并撤销其所有会话？";
        if (!window.confirm(prompt)) return;
        run(async () => {
          try {
            await request("admins/delete", { body: { username }, signal });
          } catch (error) {
            // Another admin may have removed the target or left only the current account.
            if (error.status === 404 || error.status === 409) await refresh(signal);
            throw error;
          }
          if (signal.aborted) return;
          if (self) showLogin("当前管理员账号已删除。");
          else await refresh(signal, "已删除管理员「" + username + "」。");
        });
      });
      row.append(element("span", "", username + (self ? "（当前账号）" : "")), remove);
      list.append(row);
    }
    message([feedback, accounts.length === 1 ? "至少需要保留一个管理员。" : ""].filter(Boolean).join(" "));
  }

  let busy = false;
  async function run(action) {
    if (busy || !session) return;
    const signal = session.signal;
    busy = true;
    dialog.setAttribute("aria-busy", "true");
    form.querySelector("button").disabled = true;
    try {
      await action(signal);
    } catch (error) {
      if (!signal.aborted && !hasExpired(error)) message(errorText(error), true);
    } finally {
      if (!signal.aborted) {
        busy = false;
        form.querySelector("button").disabled = false;
        dialog.removeAttribute("aria-busy");
      }
    }
  }

  document.getElementById("manage-accounts").addEventListener("click", () => {
    session = new AbortController();
    dialog.showModal();
    message("正在加载管理员…");
    run(signal => refresh(signal));
  });
  dialog.addEventListener("close", () => {
    session?.abort();
    session = null;
    busy = false;
    list.replaceChildren();
    form.reset();
    form.querySelector("button").disabled = false;
    dialog.removeAttribute("aria-busy");
  });
  form.addEventListener("submit", event => {
    event.preventDefault();
    const username = document.getElementById("account-name").value.trim();
    const password = document.getElementById("account-password").value;
    const bytes = new TextEncoder().encode(password).length;
    if (!username || bytes < 12 || bytes > 72) {
      message("请填写用户名和 12–72 个 UTF-8 字节的密码。", true);
      return;
    }
    run(async signal => {
      await request("admins/create", { body: { username, password }, signal });
      if (signal.aborted) return;
      form.reset();
      await refresh(signal, "已添加管理员「" + username + "」。");
    });
  });
}
