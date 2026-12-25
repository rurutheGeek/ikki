// Starts the plugins the user turned on and gives each what docs/plugins.md
// describes. A plugin that fails stops neither the page nor the others.
const setup = JSON.parse(document.getElementById("ikki-plugins").textContent);

async function request(method, path, body) {
  const r = await fetch("/api/v1" + path, {
    method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body),
  });
  const answer = await r.json().catch(() => null);
  if (!r.ok) throw Object.assign(new Error((answer && answer.error) || "status " + r.status), { status: r.status });
  return answer;
}

// calls back once, when the element comes into view: what is in a tab that
// nobody opens is never asked for
function whenSeen(el, run) {
  new IntersectionObserver((entries, watcher) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    watcher.disconnect();
    run();
  }, { rootMargin: "300px" }).observe(el);
}

function start(plugin) {
  const failed = (e) => console.error("plugin " + plugin.id + ":", e);
  const mine = `.plugin-place[data-plugin="${plugin.id}"]`;
  const data = "/plugins/" + plugin.id + "/data";
  const actions = {};

  function broken(el) {
    const p = document.createElement("div");
    p.className = "error";
    p.textContent = setup.failed;
    el.replaceChildren(p);
  }

  // fills a place that plugin.json declares, if this page has it
  function place(kind, id, render) {
    document.querySelectorAll(`${mine}[data-place="${kind}"]`).forEach((el) => {
      if (el.dataset.id !== id) return;
      const about = { path: el.dataset.rest || "", query: new URLSearchParams(location.search), item: el.dataset.item || null };
      whenSeen(el, async () => {
        try { await render(el, about); } catch (e) { failed(e); broken(el); }
      });
    });
  }

  document.addEventListener("click", async (e) => {
    const b = e.target.closest(`[data-plugin="${plugin.id}"][data-action]`);
    const run = b && actions[b.dataset.action];
    if (!run) return;
    const menu = b.closest("dialog");
    try {
      await run({ item: b.closest("[data-item]").dataset.item, title: menu.querySelector(".q-title").textContent });
      menu.close();
    } catch (err) { failed(err); window.ikkiSay(""); }
  });

  const ikki = {
    id: plugin.id,
    version: setup.ikki,
    lang: setup.lang,
    user: setup.user,
    lots: setup.lots,
    t: (texts) => texts[setup.lang] || texts.en || Object.values(texts)[0],
    page: (id, render) => place("pages", id, render),
    home: (id, render) => place("home", id, render),
    itemTab: (id, render) => place("item_tabs", id, render),
    quickAction: (id, run) => { actions[id] = run; },
    api: request,
    // runs a method of the plugin's server.js
    call: (method, args) => request("POST", `/plugins/${plugin.id}/call/${encodeURIComponent(method)}`, args ?? null),
    data: {
      all: (prefix = "") => request("GET", data + "?prefix=" + encodeURIComponent(prefix)),
      get: (key) => request("GET", data + "/" + key).catch((e) => { if (e.status === 404) return null; throw e; }),
      set: (key, value) => request("PUT", data + "/" + key, value),
      delete: (key) => request("DELETE", data + "/" + key),
    },
    // the cards of works, as everywhere in ikki, in the order of their ids
    async cards(ids) {
      if (!ids.length) return [];
      const r = await fetch("/cards?ids=" + ids.map(encodeURIComponent).join(","));
      if (!r.ok || r.redirected) throw new Error("status " + r.status);
      const box = document.createElement("template");
      box.innerHTML = await r.text();
      return Array.from(box.content.querySelectorAll(".poster-wrap"));
    },
    say(message, undo) {
      window.ikkiSay(message, undo ? "plugin" : null, () => {
        document.getElementById("quick-toast").hidden = true;
        Promise.resolve().then(undo).catch((e) => { failed(e); window.ikkiSay(""); });
      });
    },
  };
  import(plugin.script).then((m) => m.default(ikki)).catch((e) => {
    failed(e);
    document.querySelectorAll(mine).forEach(broken);
  });
}

setup.plugins.forEach(start);
