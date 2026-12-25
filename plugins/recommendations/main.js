// Works you may like. The server names them (GET /api/v1/suggestions); this
// shows them and remembers which ones you do not want to see.
const CROSS = '<svg class="icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6l-12 12M6 6l12 12"/></svg>';
const BACK = '<svg class="icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14l-4 -4l4 -4M5 10h11a4 4 0 1 1 0 8h-1"/></svg>';

export default function (ikki) {
  const text = {
    all: ikki.t({ en: "All", ja: "すべて" }),
    hidden: ikki.t({ en: "Hidden", ja: "非表示" }),
    hide: ikki.t({ en: "Hide", ja: "非表示にする" }),
    show: ikki.t({ en: "Show again", ja: "非表示をやめる" }),
    more: ikki.t({ en: "Show more", ja: "もっと見る" }),
    none: ikki.t({ en: "Nothing to recommend yet.", ja: "おすすめする作品はまだありません。" }),
    noneHidden: ikki.t({ en: "Nothing is hidden.", ja: "非表示の作品はありません。" }),
    like: (title) => ikki.t({ en: "From " + title, ja: "「" + title + "」から" }),
    by: (name) => ikki.t({ en: "Rated by " + name, ja: name + "の評価" }),
  };

  function make(tag, className, content) {
    const el = document.createElement(tag);
    el.className = className;
    if (content) el.textContent = content;
    return el;
  }

  // one key for each hidden work, so that two open pages cannot undo each other
  const hiddenIDs = async () => Object.keys(await ikki.data.all()).filter((k) => k.startsWith("hidden.")).map((k) => k.slice(7));

  // the line under a card: why the work is here, and a button to hide it. A
  // card hidden just now stays in its place, faded, and the button brings it back.
  function addLine(card, id, reason, isHidden) {
    const line = make("div", "step");
    const why = make("span", "at dim", reason);
    why.title = reason;
    const button = make("button", "btn subtle icon-only sm");
    button.type = "button";
    function draw() {
      card.classList.toggle("rec-hidden", isHidden);
      button.innerHTML = isHidden ? BACK : CROSS;
      button.title = isHidden ? text.show : text.hide;
      button.setAttribute("aria-label", button.title);
    }
    button.addEventListener("click", async () => {
      button.disabled = true;
      try {
        await (isHidden ? ikki.data.delete("hidden." + id) : ikki.data.set("hidden." + id, true));
        isHidden = !isHidden;
        draw();
      } catch (e) { ikki.say(""); }
      button.disabled = false;
    });
    draw();
    line.append(why, button);
    card.append(line);
  }

  const reasonOf = ({ because }) => because.item ? text.like(because.item.title) : because.user ? text.by(because.user) : "";

  async function tiles(works) {
    const cards = await ikki.cards(works.map((w) => w.item.id));
    const byID = new Map(works.map((w) => [w.item.id, w]));
    cards.forEach((card) => {
      const id = card.querySelector("[data-item]").dataset.item;
      addLine(card, id, reasonOf(byID.get(id)), false);
    });
    return cards;
  }

  // hands out the works that are not hidden, some at a time
  function reader(lot, hidden) {
    const skip = new Set(hidden);
    let offset = 0, waiting = [], more = true;
    return async function next(count) {
      while (waiting.length <= count && more) { // one more than asked for tells whether there is a next time
        const got = await ikki.api("GET", `/suggestions?limit=100&offset=${offset}` + (lot ? "&lot=" + encodeURIComponent(lot) : ""));
        offset += 100;
        more = got.more;
        waiting.push(...got.items.filter((w) => !skip.has(w.item.id)));
      }
      return { works: waiting.splice(0, count), more: waiting.length > 0 };
    };
  }

  ikki.home("top", async (el) => {
    const { works } = await reader("", await hiddenIDs())(12);
    if (!works.length) { el.replaceChildren(make("p", "dim", text.none)); return; }
    const row = make("div", "hscroll");
    row.append(...await tiles(works));
    el.replaceChildren(row);
  });

  ikki.page("list", async (el, { query }) => {
    const lot = query.get("lot") || "", showHidden = query.has("hidden");
    const chips = make("nav", "chips mb");
    function chip(name, address, on) {
      const a = make("a", "chip" + (on ? " on" : ""), name);
      a.href = address;
      chips.append(a);
    }
    chip(text.all, "?", !lot && !showHidden);
    ikki.lots.forEach((l) => chip(l.name, "?lot=" + l.id, l.id === lot && !showHidden));
    chip(text.hidden, "?hidden", showHidden);
    const grid = make("div", "posters");
    el.replaceChildren(chips, grid);

    const hidden = await hiddenIDs();
    if (showHidden) {
      for (let i = 0; i < hidden.length; i += 100) {
        const cards = await ikki.cards(hidden.slice(i, i + 100));
        cards.forEach((card) => addLine(card, card.querySelector("[data-item]").dataset.item, "", true));
        grid.append(...cards);
      }
      if (!grid.children.length) el.append(make("p", "dim", text.noneHidden));
      return;
    }
    const next = reader(lot, hidden);
    const button = make("button", "btn outline", text.more);
    async function add() {
      button.disabled = true;
      try {
        const { works, more } = await next(48);
        grid.append(...await tiles(works));
        button.hidden = !more;
      } finally { button.disabled = false; }
    }
    await add();
    if (!grid.children.length) { el.append(make("p", "dim", text.none)); return; }
    const foot = make("div", "row mt");
    foot.style.justifyContent = "center";
    foot.append(button);
    button.addEventListener("click", () => add().catch(() => ikki.say("")));
    el.append(foot);
  });
}
