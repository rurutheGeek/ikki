// Workouts, templates, exercises and measurements. Every record is kept in the
// shape Ryot exports, under the key ikki's import gives it (docs/plugins.md).
import { LOTS, best, complete, history, imperial, lotOf, metric, moment, num, totals } from "./calc.js";
import { EQUIPMENT, LIBRARY, MUSCLES } from "./exercises.js";
import { has, texts } from "./text.js";

const SETS = ["normal", "warm_up", "drop", "failure"];
const COLORS = ["#228be6", "#40c057", "#fd7e14", "#be4bdb", "#fa5252", "#15aabf"];
const PAGES = ["workouts", "templates", "exercises", "measurements"];

export default function (ikki) {
  const t = texts(ikki);
  const root = "/p/fitness/log";
  const lang = ikki.lang;
  const number = (x, digits = 2) => new Intl.NumberFormat(lang, { maximumFractionDigits: digits }).format(x);
  const day = (x) => new Date(x).toLocaleString(lang, { dateStyle: "medium", timeStyle: "short" });
  const newID = (kind) => kind + "_" + Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => "abcdefghijklmnopqrstuvwxyz234567"[b % 32]).join("");
  const kg = (unit) => (imperial(unit) ? "lb" : "kg");
  const km = (unit) => (imperial(unit) ? ikki.t({ en: "mi", ja: "マイル" }) : "km");

  // make("div.card", {href: ...}, child, "text", ...)
  function make(what, props, ...children) {
    const [tag, ...classes] = what.split(".");
    const el = document.createElement(tag);
    el.className = classes.join(" ");
    for (const [k, v] of Object.entries(props || {})) {
      if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
      else if (k in el && k !== "list") el[k] = v;
      else el.setAttribute(k, v);
    }
    el.append(...children.flat().filter((x) => x !== null && x !== undefined && x !== false));
    return el;
  }
  const button = (style, label, onclick) => make("button.btn" + style, { type: "button", onclick }, label);
  const link = (style, label, to) => make("a.btn" + style, { href: root + to }, label);
  const field = (label, input) => make("div.field", {}, make("label", {}, label, input));
  const select = (options, value, onchange) => {
    const el = make("select", { onchange: () => onchange?.(el.value) }, options.map(([v, name]) => make("option", { value: v }, name)));
    el.value = value;
    return el;
  };
  const exerciseAt = (id, from = "") => from + "/exercises?id=" + encodeURIComponent(id); // an id can have a slash
  const go = (to) => { location.href = root + to; };
  const local = (x) => { const d = new Date(x); return new Date(d - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16); };

  function minutes(x) { // 90.5 -> 1時間30分30秒
    let s = Math.round(x * 60);
    const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
    s %= 60;
    const parts = [h && h + t("hour"), m && m + t("min"), s && s + t("sec")].filter(Boolean);
    return parts.length ? parts.join(lang === "ja" ? "" : " ") : 0 + t("min");
  }
  function show(kind, value, unit) {
    switch (kind) {
      case "weight": case "volume": case "one_rm": return number(value) + " " + kg(unit);
      case "distance": return number(value) + " " + km(unit);
      case "pace": return number(value * 60, 1) + " " + km(unit) + "/h";
      case "duration": case "time": return minutes(value);
    }
    return number(value) + (lang === "ja" ? "" : " ") + t("times");
  }
  const facts = (list) => make("div.fit-facts", {}, list.filter(Boolean).map((x) => make("span", {}, x)));

  // what is stored, by list; key and record of each
  async function load(...names) {
    const out = {};
    await Promise.all(names.map(async (name) => {
      out[name] = Object.entries(await ikki.data.all(name + ":")).map(([key, record]) => ({ key, record }));
    }));
    return out;
  }
  const one = async (key) => (await ikki.data.all(key))[key]; // what may not be there
  const workoutsOf = (list) => list.map(({ key, record }) => ({ ...record.details, key, record })).filter((w) => w.information?.exercises)
    .sort((a, b) => Date.parse(b.end_time) - Date.parse(a.end_time));
  const templatesOf = (list) => list.map(({ key, record }) => ({ ...record.details, key, record })).filter((w) => w.information?.exercises)
    .sort((a, b) => a.name.localeCompare(b.name, lang));

  // the library, and the exercises somebody made
  function catalogue(own) {
    const all = new Map(LIBRARY);
    for (const { key, record } of own) {
      if (!record.details) continue; // one of the library, with a review or a list
      const d = record.details;
      all.set(record.id, { id: record.id, name: record.name, lot: lotOf(d.lot), equipment: d.equipment, muscles: d.muscles || [], images: d.images || [], instructions: d.instructions || [], own: key });
    }
    return all;
  }
  const nameOf = (all, id) => all.get(id)?.name || id;

  async function removeWithUndo(key, record, to) {
    await ikki.data.delete(key);
    sessionStorage.setItem("fitness-undo", JSON.stringify({ key, record }));
    go(to);
  }
  function offerUndo() {
    const saved = sessionStorage.getItem("fitness-undo");
    if (!saved) return;
    sessionStorage.removeItem("fitness-undo");
    const { key, record } = JSON.parse(saved);
    ikki.say(t("deleted"), async () => { await ikki.data.set(key, record); location.reload(); });
  }

  // shows a long list bit by bit
  function longList(el, items, draw, size = 20) {
    const list = make("div.fit-list"), more = button(".outline", t("more"), add);
    let at = 0;
    function add() {
      list.append(...items.slice(at, at += size).map(draw));
      more.hidden = at >= items.length;
    }
    add();
    el.append(items.length ? list : make("p.dim", {}, t("none")), make("div.row.mt", { style: "justify-content:center" }, more));
  }

  function chart(points, label) { // points: [time, value], oldest first
    if (points.length < 2) return null;
    const W = Math.max(280, (document.querySelector(".fit-nav")?.clientWidth || 640) - 34), H = 180, L = 52, R = 12, T = 12, B = 24;
    const xs = points.map((p) => p[0]), ys = points.map((p) => p[1]);
    const x0 = Math.min(...xs), x1 = Math.max(...xs), y0 = Math.min(...ys), y1 = Math.max(...ys);
    const x = (v) => L + ((v - x0) / (x1 - x0 || 1)) * (W - L - R), y = (v) => (y1 === y0 ? (T + H - B) / 2 : T + ((y1 - v) / (y1 - y0)) * (H - T - B));
    const svg = (tag, attrs, text) => {
      const el = document.createElementNS("http://www.w3.org/2000/svg", tag);
      for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
      if (text !== undefined) el.textContent = text;
      return el;
    };
    const box = svg("svg", { viewBox: `0 0 ${W} ${H}`, class: "fit-chart", role: "img", "aria-label": label });
    for (const v of y1 === y0 ? [y1] : [y1, y0]) {
      box.append(svg("path", { class: "grid", d: `M${L} ${y(v)}H${W - R}` }), svg("text", { x: L - 6, y: y(v) + 4, "text-anchor": "end" }, number(v)));
    }
    const date = (v) => new Date(v).toLocaleDateString(lang, { dateStyle: "medium" });
    box.append(svg("text", { x: L, y: H - 6 }, date(x0)), svg("text", { x: W - R, y: H - 6, "text-anchor": "end" }, date(x1)),
      svg("path", { class: "line", d: "M" + points.map((p) => x(p[0]) + " " + y(p[1])).join("L") }));
    for (const [a, b] of points) {
      const dot = svg("circle", { cx: x(a), cy: y(b), r: points.length > 60 ? 2 : 3.5 });
      dot.append(svg("title", {}, `${date(a)}  ${number(b)}`));
      box.append(dot);
    }
    return box;
  }

  // ---- workouts and templates

  function sumOf(w) {
    const all = { weight: 0, reps: 0, duration: 0, distance: 0 };
    for (const e of w.information.exercises) {
      const x = totals(e.sets);
      all.weight += metric(e.unit_system, "weight", x.weight);
      all.distance += metric(e.unit_system, "distance", x.distance);
      all.reps += x.reps;
      all.duration += x.duration;
    }
    return ["weight", "reps", "distance", "duration"].filter((k) => all[k] > 0).map((k) => show(k, all[k]));
  }
  const setsOf = (w, all) => w.information.exercises.map((e) => `${nameOf(all, e.id)} × ${e.sets.length}`).join(lang === "ja" ? "、" : ", ");

  function card(kind, all, records) {
    return (w) => make("a.card", { href: `${root}/${kind}/${w.id}` }, make("strong", {}, w.name || t(kind)),
      facts([w.end_time && day(w.start_time || w.end_time), num(w.duration) > 0 && minutes(w.duration / 60), ...sumOf(w), records && recordsIn(w, records) > 0 && `${t("records")} ${recordsIn(w, records)}`]),
      make("div.small.dim", {}, setsOf(w, all)));
  }
  const recordsIn = (w, records) => w.information.exercises.reduce((n, e, i) => n + e.sets.reduce((m, _, s) => m + (records.get(`${w.id}/${i}/${s}`)?.length || 0), 0), 0);

  async function workoutList(el) {
    const [stored, draft] = await Promise.all([load("workouts", "exercises"), one("draft")]);
    const list = workoutsOf(stored.workouts), all = catalogue(stored.exercises);
    el.append(make("div.row.mb", {}, link("", t("new_workout"), "/workouts/new"), draft && link(".outline", t("resume"), "/workouts/new?draft")));
    longList(el, list, card("workouts", all, history(list).records));
  }
  async function templateList(el) {
    const stored = await load("workout_templates", "exercises");
    el.append(make("div.row.mb", {}, link("", t("new_template"), "/templates/new")));
    longList(el, templatesOf(stored.workout_templates), card("templates", catalogue(stored.exercises)));
  }

  const colorOf = (groups, i) => groups.find((g) => g.exercises.includes(i))?.color;
  const groupStyle = (c) => (c ? { style: `border-left:4px solid ${/^(#|rgb|hsl)/.test(c) ? c : `var(--${c}, ${c})`}` } : {});

  function setTable(e, i, w, records) {
    const { fields } = LOTS[lotOf(e.lot)];
    const extra = ["rpe", "rest", "note"].filter((k) => e.sets.some((s) => s[k === "rest" ? "rest_time" : k]));
    return make("div.fit-scroll", {}, make("table.fit-sets", {},
      make("thead", {}, make("tr", {}, make("th", {}, t("set")), fields.map((f) => make("th", {}, t(f))), extra.map((k) => make("th", {}, t(k))), make("th", {}, records ? t("records") : ""))),
      make("tbody", {}, e.sets.map((s, n) => make("tr", {},
        make("td.set", {}, String(n + 1), s.lot && s.lot !== "normal" ? " " + t(s.lot) : ""),
        fields.map((f) => make("td.value", {}, num(s.statistic?.[f]) === null ? "" : show(f, num(s.statistic[f]), e.unit_system))),
        extra.map((k) => make("td", { "data-label": t(k) }, String(s[k === "rest" ? "rest_time" : k] ?? ""))),
        make("td", { "data-label": t("records") }, (records?.get(`${w.id}/${i}/${n}`) || []).map(t).join(lang === "ja" ? "・" : ", ")))))));
  }

  async function workoutPage(el, kind, id) {
    const store = kind === "templates" ? "workout_templates" : "workouts";
    const stored = await load(store, "exercises");
    const list = (kind === "templates" ? templatesOf : workoutsOf)(stored[store]), all = catalogue(stored.exercises);
    const w = list.find((x) => x.id === id);
    if (!w) return el.append(make("p.dim", {}, t("not_found")));
    const records = kind === "workouts" ? history(list).records : null;
    const info = w.information, groups = info.supersets || [];
    el.append(make("h2", {}, w.name || t(kind)),
      facts([w.end_time && `${day(w.start_time)} – ${day(w.end_time)}`, num(w.duration) > 0 && minutes(w.duration / 60), ...sumOf(w), num(w.calories_burnt) > 0 && number(num(w.calories_burnt)) + " kcal"]),
      make("div.row.mt.mb", {},
        kind === "templates" ? link("", t("start"), "/workouts/new?template=" + encodeURIComponent(id)) : link("", t("repeat"), "/workouts/new?repeat=" + encodeURIComponent(id)),
        link(".outline", t("edit"), `/${kind}/${id}/edit`),
        kind === "workouts" && link(".outline", t("as_template"), "/templates/new?workout=" + encodeURIComponent(id)),
        button(".danger.outline", t("remove"), () => removeWithUndo(w.key, w.record, "/" + kind).catch(() => ikki.say("")))),
      info.comment ? make("p", { style: "white-space:pre-wrap" }, info.comment) : "", photos(info.assets));
    info.exercises.forEach((e, i) => el.append(make("div.card.fit-ex", groupStyle(colorOf(groups, i)),
      make("h3", {}, make("a", { href: exerciseAt(e.id, root) }, nameOf(all, e.id))),
      (e.notes || []).map((n) => make("div.small", { style: "white-space:pre-wrap" }, n)), photos(e.assets), setTable(e, i, w, records))));
  }
  function photos(assets) {
    const list = (assets?.remote_images || assets || []);
    return Array.isArray(list) && list.length ? make("div.fit-photos.mt", {}, list.filter((x) => /^https?:/.test(x)).map((src) => make("img", { src, alt: "", loading: "lazy" }))) : "";
  }

  // ---- writing down a workout

  const emptySet = (from) => ({ lot: "normal", statistic: from ? { ...from.statistic } : {}, ...(from?.rest_time ? { rest_time: from.rest_time } : {}) });
  const fresh = (exercises) => exercises.map((e) => ({ id: e.id, lot: e.lot, notes: [...(e.notes || [])], unit_system: e.unit_system,
    sets: e.sets.map((s) => ({ lot: s.lot || "normal", statistic: Object.fromEntries(LOTS[lotOf(e.lot)].fields.filter((f) => num(s.statistic?.[f]) !== null).map((f) => [f, s.statistic[f]])), ...(s.rest_time ? { rest_time: s.rest_time } : {}) })) }));

  async function editor(el, kind, id, query) {
    const isTemplate = kind === "templates";
    const [stored, settings, draft] = await Promise.all([load("workouts", "workout_templates", "exercises"), one("settings"), one("draft")]);
    const workouts = workoutsOf(stored.workouts), templates = templatesOf(stored.workout_templates), all = catalogue(stored.exercises);
    const own = id && (isTemplate ? templates : workouts).find((x) => x.id === id);
    if (id && !own) return el.append(make("p.dim", {}, t("not_found")));
    const isNew = !id && !isTemplate;
    const known = history(workouts).exercises;

    let d;
    if (own) {
      const { key, record, ...details } = structuredClone(own);
      d = details;
    } else if (isNew && query.has("draft") && draft) {
      d = draft;
    } else {
      const from = templates.find((x) => x.id === query.get("template")) || workouts.find((x) => x.id === (query.get("repeat") || query.get("workout")));
      d = { id: newID(isTemplate ? "wot" : "wor"), name: from?.name || "",
        information: { exercises: from ? fresh(from.information.exercises) : [], supersets: structuredClone(from?.information.supersets || []) } };
      if (!isTemplate) d.start_time = new Date().toISOString();
      if (query.get("template") && from) d.template_id = from.id;
      if (query.get("repeat") && from) d.repeated_from = from.id;
      if (isTemplate && from?.information.comment) d.information.comment = from.information.comment;
    }
    const info = d.information;
    // which superset an exercise is in is kept on the exercise while editing, so that it moves along
    const groups = (info.supersets || []).map((g) => g.color);
    info.exercises.forEach((e, i) => { e.group ??= (info.supersets || []).findIndex((g) => g.exercises.includes(i)); });
    while (groups.length < COLORS.length) groups.push(COLORS.find((c) => !groups.includes(c)));

    let timer, ended = false; // a workout that is under way survives closing the page
    const changed = () => {
      if (!isNew) return;
      clearTimeout(timer);
      timer = setTimeout(() => { if (!ended) ikki.data.set("draft", d).catch(() => ikki.say("")); }, 600);
    };

    const name = make("input", { value: d.name || "", oninput: () => { d.name = name.value; changed(); } });
    const start = make("input", { type: "datetime-local", oninput: () => { if (start.value) d.start_time = new Date(start.value).toISOString(); changed(); } });
    const end = make("input", { type: "datetime-local", oninput: () => { d.end_time = end.value ? new Date(end.value).toISOString() : undefined; changed(); } });
    if (!isTemplate) { start.value = local(d.start_time); if (d.end_time) end.value = local(d.end_time); }
    const calories = make("input", { type: "number", min: 0, step: "any", value: d.calories_burnt ?? "", oninput: () => { d.calories_burnt = calories.value || undefined; changed(); } });
    const comment = make("textarea", { value: info.comment || "", oninput: () => { info.comment = comment.value || undefined; changed(); } });
    const list = make("div"), error = make("div.fit-error", { role: "alert" });

    function input(f, set, e) {
      const st = set.statistic;
      if (f !== "duration") {
        const el = make("input", { type: "number", min: 0, step: "any", inputMode: "decimal", value: st[f] ?? "", "aria-label": t(f), oninput: () => { if (el.value === "") delete st[f]; else st[f] = el.value; changed(); } });
        return el;
      }
      const total = Math.round((num(st.duration) || 0) * 60);
      const put = () => { const v = (num(m.value) || 0) * 60 + (num(s.value) || 0); if (v) st.duration = String(Math.round((v / 60) * 1e6) / 1e6); else delete st.duration; changed(); };
      const m = make("input", { type: "number", min: 0, value: Math.floor(total / 60) || "", "aria-label": t("min"), oninput: put });
      const s = make("input", { type: "number", min: 0, value: total % 60 || "", "aria-label": t("sec"), oninput: put });
      return make("div.time", {}, m, t("min"), s, t("sec"));
    }
    const header = (f, e) => t(f) + (f === "weight" ? ` (${kg(e.unit_system)})` : f === "distance" ? ` (${km(e.unit_system)})` : "");

    function draw() {
      list.replaceChildren(...info.exercises.map((e, i) => {
        const { fields } = LOTS[lotOf(e.lot)];
        const redraw = (change) => () => { change(); draw(); changed(); };
        const move = (to) => redraw(() => { info.exercises.splice(to, 0, info.exercises.splice(i, 1)[0]); });
        const notes = make("textarea", { value: (e.notes || []).join("\n"), style: "min-height:2.4rem", rows: 1, "aria-label": t("note"), placeholder: t("note"), oninput: () => { e.notes = notes.value ? [notes.value] : []; changed(); } });
        const icon = (text, label, onclick, off) => make("button.btn.subtle.icon-only", { type: "button", title: label, "aria-label": label, disabled: !!off, onclick }, text);
        return make("div.card.fit-ex.fit-edit", groupStyle(groups[e.group]),
          make("div.row.between", {}, make("h3", {}, nameOf(all, e.id)), make("div.row", { style: "gap:.1rem" },
            icon("↑", t("up"), move(i - 1), i === 0), icon("↓", t("down"), move(i + 1), i === info.exercises.length - 1),
            icon("✕", t("remove"), redraw(() => info.exercises.splice(i, 1))))),
          make("div.fit-scroll", {}, make("table.fit-sets", {},
            make("thead", {}, make("tr", {}, ["set", ...fields].map((f) => make("th", {}, header(f, e))), ["rpe", "rest", "note"].map((f) => make("th", {}, t(f))), isTemplate ? "" : make("th", {}, t("done")), make("th"))),
            make("tbody", {}, e.sets.map((s, n) => {
              const rpe = make("input", { type: "number", min: 0, max: 10, value: s.rpe ?? "", "aria-label": t("rpe"), oninput: () => { s.rpe = rpe.value === "" ? undefined : Math.min(10, Math.max(0, Math.round(rpe.value))); changed(); } });
              const rest = make("input", { type: "number", min: 0, value: s.rest_time ?? "", "aria-label": t("rest"), oninput: () => { s.rest_time = rest.value === "" ? undefined : Math.min(65535, Math.max(0, Math.round(rest.value))); changed(); } });
              const note = make("input.note", { value: s.note || "", "aria-label": t("note"), oninput: () => { s.note = note.value || undefined; changed(); } });
              const check = make("input", { type: "checkbox", checked: !!s.confirmed_at, "aria-label": t("done"), onchange: () => { s.confirmed_at = check.checked ? new Date().toISOString() : undefined; changed(); } });
              return make("tr", {}, make("td.set", {}, select(SETS.map((x) => [x, `${n + 1} ${t(x)}`]), SETS.includes(s.lot) ? s.lot : "normal", (v) => { s.lot = v; changed(); })),
                fields.map((f) => make("td.value", { "data-label": header(f, e) }, input(f, s, e))), make("td", { "data-label": t("rpe") }, rpe), make("td", { "data-label": t("rest") }, rest), make("td.words", { "data-label": t("note") }, note), isTemplate ? "" : make("td.done", { "data-label": t("done") }, check),
                make("td.del", {}, icon("✕", t("remove"), redraw(() => e.sets.splice(n, 1)), e.sets.length === 1)));
            })))),
          make("div.row.mt", { style: "margin-top:.5rem" }, button(".outline.sm", t("add_set"), redraw(() => e.sets.push(emptySet(e.sets.at(-1))))),
            make("label.row", { style: "gap:.4rem;margin:0" }, t("unit"), select([["Metric", t("metric")], ["Imperial", t("imperial")]], imperial(e.unit_system) ? "Imperial" : "Metric", (v) => { e.unit_system = v; ikki.data.set("settings", { ...settings, unit: v }).catch(() => {}); draw(); changed(); })),
            make("label.row", { style: "gap:.4rem;margin:0" }, t("superset"), select([[-1, t("single")], ...groups.map((_, g) => [g, String.fromCharCode(65 + g)])], e.group ?? -1, (v) => { e.group = Number(v); draw(); changed(); }))),
          notes);
      }));
    }
    draw();

    async function save(b) {
      error.textContent = "";
      if (!info.exercises.length || info.exercises.some((e) => !e.sets.length)) { error.textContent = t("need_exercise"); return; }
      const finished = { ...d };
      if (!isTemplate) {
        finished.end_time = d.end_time || new Date().toISOString();
        const length = Math.round((Date.parse(finished.end_time) - Date.parse(d.start_time)) / 1000);
        if (length < 0) { error.textContent = t("need_time"); return; }
        // a length that differs from the times, as when there was a pause, stays until they are changed
        if (!own || own.start_time !== d.start_time || own.end_time !== finished.end_time) finished.duration = length;
      } else finished.created_on ??= new Date().toISOString();
      const supersets = groups.map((color, g) => ({ color, exercises: info.exercises.flatMap((e, i) => (e.group === g ? [i] : [])) })).filter((g) => g.exercises.length > 1);
      finished.name = finished.name || t(kind);
      finished.information = { ...info, supersets, exercises: info.exercises.map(({ group, ...e }) => e) };
      const records = isTemplate ? null : history([...workouts.filter((w) => w.id !== d.id), finished]).records;
      b.disabled = true;
      ended = true;
      clearTimeout(timer);
      try {
        const key = own?.key || `${isTemplate ? "workout_templates" : "workouts"}:${d.id}`;
        await ikki.data.set(key, { ...(own?.record || { collections: [] }), details: complete(finished, records) });
        if (isNew) await ikki.data.delete("draft");
        go(`/${kind}/${d.id}`);
      } catch (e) { ended = false; b.disabled = false; ikki.say(""); }
    }
    const saveButton = button("", t("save"), () => save(saveButton));
    el.append(make("div.fit-form", {}, field(t("name"), name), ...(isTemplate ? [] : [field(t("started"), start), field(t("ended"), end), field(t("calories"), calories)])),
      field(t("comment"), comment), list,
      make("div.row.mt", {}, button(".outline", t("add_exercise"), async () => {
        const e = await pick(all, known);
        if (!e) return;
        const last = known.get(e.id)?.times.at(-1)?.entries[0];
        info.exercises.push(last ? { ...fresh([last])[0], notes: [], group: -1 } : { id: e.id, lot: e.lot, notes: [], unit_system: settings?.unit || "Metric", sets: [emptySet()], group: -1 });
        draw();
        changed();
      })),
      error, make("div.row", {}, saveButton, isNew
        ? button(".danger.outline", t("discard"), async () => { ended = true; clearTimeout(timer); try { await ikki.data.delete("draft"); go("/workouts"); } catch (e) { ikki.say(""); } })
        : link(".outline", t("cancel"), own ? `/${kind}/${id}` : "/" + kind)));
  }

  // ---- exercises

  // filters, and what matches them
  function finder(all, known, draw) {
    const now = { q: "", muscle: "", equipment: "", lot: "", mine: false };
    const update = () => {
      const words = now.q.toLowerCase().split(/\s+/).filter(Boolean);
      draw([...all.values()].filter((e) => words.every((w) => e.name.toLowerCase().includes(w)) && (!now.muscle || e.muscles.includes(now.muscle)) &&
        (!now.equipment || e.equipment === now.equipment) && (!now.lot || e.lot === now.lot) && (!now.mine || known.has(e.id)))
        .sort((a, b) => (known.get(b.id)?.times.length || 0) - (known.get(a.id)?.times.length || 0) || a.name.localeCompare(b.name, lang)));
    };
    const choose = (key, label, values) => select([["", label + ": " + t("all")], ...values.map((v) => [v, t(v)])], "", (v) => { now[key] = v; update(); });
    const q = make("input", { type: "search", placeholder: t("search"), "aria-label": t("search"), oninput: () => { now.q = q.value; update(); } });
    const mine = make("input", { type: "checkbox", onchange: () => { now.mine = mine.checked; update(); } });
    return { box: make("div.fit-form", {}, q, choose("muscle", t("muscles"), MUSCLES), choose("equipment", t("equipment"), EQUIPMENT), choose("lot", t("kind"), Object.keys(LOTS)), make("label.check", {}, mine, t("done_only"))), update, focus: () => q.focus() };
  }
  const about = (e, known) => [known.get(e.id) && `${known.get(e.id).times.length}${lang === "ja" ? "" : " "}${t("times")}`, e.equipment && t(e.equipment), ...e.muscles.slice(0, 3).map(t)].filter(Boolean).join(" · ");

  function pick(all, known) {
    return new Promise((done) => {
      let chosen = null;
      const list = make("div.fit-pick", { style: "height:55vh" });
      const find = finder(all, known, (found) => list.replaceChildren(...found.slice(0, 100).map((e) => make("button", { type: "button", onclick: () => { chosen = e; box.close(); } }, e.name, make("div.small.dim", {}, about(e, known))))));
      const box = make("dialog", { onclose: () => { box.remove(); done(chosen); } }, make("div.head", {}, make("strong", {}, t("add_exercise")), button(".subtle.sm", t("cancel"), () => box.close())), find.box, list);
      document.body.append(box);
      find.update();
      box.showModal();
      find.focus();
    });
  }

  async function exerciseList(el) {
    const stored = await load("workouts", "exercises");
    const known = history(workoutsOf(stored.workouts)).exercises, results = make("div.mt");
    const find = finder(catalogue(stored.exercises), known, (found) => {
      results.replaceChildren();
      longList(results, found, (e) => make("a.card", { href: exerciseAt(e.id, root) }, make("strong", {}, e.name), make("div.small.dim", {}, about(e, known))), 50);
    });
    el.append(make("div.row.mb", {}, link("", t("new_exercise"), "/exercises/new")), find.box, results);
    find.update();
  }

  async function exercisePage(el, id) {
    const stored = await load("workouts", "exercises");
    const e = catalogue(stored.exercises).get(id), known = history(workoutsOf(stored.workouts)), mine = known.exercises.get(id);
    if (!e && !mine) return el.append(make("p.dim", {}, t("not_found")));
    const lot = lotOf(e?.lot || mine.times.at(-1).entries[0].lot);
    const unit = mine?.times.at(-1).entries[0].unit_system;
    el.append(make("h2", {}, e?.name || id), facts([t(lot), e?.equipment && t(e.equipment), e?.muscles.map(t).join(lang === "ja" ? "・" : ", ")]));
    if (e?.own) {
      const { record } = stored.exercises.find((x) => x.key === e.own);
      el.append(make("div.row.mt.mb", {}, link(".outline", t("edit"), exerciseAt(id) + "&edit"), button(".danger.outline", t("remove"), () => removeWithUndo(e.own, record, "/exercises").catch(() => ikki.say("")))));
    }
    if (mine) {
      el.append(make("h3.mt", {}, t("records")), make("div.stats", {}, LOTS[lot].bests.filter((k) => mine.bests[k]).map((k) => {
        const r = mine.bests[k], own = r.entry.unit_system;
        return make("a.card.stat", { href: `${root}/workouts/${r.workout.id}`, style: "color:var(--text)" }, make("div.small.dim", {}, t(k)), make("div.n", {}, show(k, best(k, r.entry.sets[r.set].statistic), own)), make("div.small.dim", {}, day(r.workout.end_time)));
      })));
      const back = (kind, v) => v / metric(unit, kind, 1);
      const line = LOTS[lot].bests[0] === "weight" ? "one_rm" : LOTS[lot].bests[0];
      const drawn = chart(mine.times.map(({ workout, entries }) => [Date.parse(workout.end_time), Math.max(...entries.flatMap((x) => x.sets.map((s) => metric(x.unit_system, line, best(line, s.statistic || {})) || 0)))]).filter((p) => p[1] > 0).map(([a, b]) => [a, back(line, b)]), t(line));
      if (drawn) el.append(make("h3.mt", {}, t(line) + (line === "one_rm" ? ` (${kg(unit)})` : line === "distance" ? ` (${km(unit)})` : line === "time" ? ` (${t("min")})` : "")), make("div.card", {}, drawn));
      el.append(make("h3.mt", {}, t("history")));
      longList(el, [...mine.times].reverse(), ({ workout }) => make("div.card", {}, make("a", { href: `${root}/workouts/${workout.id}` }, workout.name), make("span.small.dim", {}, " " + day(workout.end_time)),
        workout.information.exercises.flatMap((x, i) => (x.id === id ? [setTable(x, i, workout, known.records)] : []))), 10);
    }
    const reviews = stored.exercises.find((x) => x.record.id === id)?.record.reviews || [];
    if (reviews.length) el.append(make("h3.mt", {}, t("reviews")), make("div.fit-list", {}, reviews.map((r) => make("div.card", {},
      num(r.rating) === null ? "" : make("strong", {}, "★ " + number(num(r.rating) / 20, 1)), r.review?.date && make("span.small.dim", {}, " " + day(r.review.date)), r.review?.text ? make("div", { style: "white-space:pre-wrap" }, r.review.text) : ""))));
    if (e?.images.length) el.append(photos(e.images));
    const steps = make("ol");
    const fill = (list) => { if (list.length) el.append(make("h3.mt", {}, t("instructions")), steps); steps.append(...list.map((x) => make("li", {}, x))); };
    if (e?.instructions?.length) fill(e.instructions);
    else if (e?.about) fetch(e.about).then((r) => r.json()).then((x) => fill(x.instructions || [])).catch(() => {});
  }

  async function exerciseEditor(el, id) {
    const stored = await load("exercises");
    const old = id && stored.exercises.find((x) => x.record.id === id && x.record.details);
    if (id && !old) return el.append(make("p.dim", {}, t("not_found")));
    const d = { lot: "reps_and_weight", level: "beginner", muscles: [], instructions: [], ...old?.record.details };
    const name = make("input", { value: old?.record.name || "", required: true });
    const steps = make("textarea", { value: d.instructions.join("\n") });
    const muscles = MUSCLES.map((m) => make("input", { type: "checkbox", value: m, checked: d.muscles.includes(m) }));
    const lot = select(Object.keys(LOTS).map((x) => [x, t(x)]), lotOf(d.lot)), equipment = select([["", ""], ...EQUIPMENT.map((x) => [x, t(x)])], d.equipment || "");
    if (old) lot.disabled = true; // the sets there are would lose their values
    el.append(make("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const record = { reviews: [], collections: [], ...old?.record, id: id || newID("exr"), name: name.value.trim(),
        details: { ...d, lot: lot.value, equipment: equipment.value || undefined, muscles: muscles.filter((m) => m.checked).map((m) => m.value), instructions: steps.value.split("\n").map((x) => x.trim()).filter(Boolean) } };
      try { await ikki.data.set(old?.key || "exercises:" + record.id, record); go(exerciseAt(record.id)); } catch (e) { ikki.say(""); }
    } }, make("div.fit-form", {}, field(t("name"), name), field(t("kind"), lot), field(t("equipment"), equipment)),
      make("div.field", {}, make("label", {}, t("muscles")), make("div.row", {}, muscles.map((m) => make("label.check", {}, m, t(m.value))))),
      field(t("instructions"), steps), make("div.row", {}, make("button.btn", {}, t("save")), link(".outline", t("cancel"), old ? exerciseAt(id) : "/exercises"))));
  }

  // ---- measurements

  const itemName = (n) => (n === "weight" ? t("body_weight") : has(n) ? t(n) : n.replaceAll("_", " "));
  async function measurementPage(el) {
    const [stored, settings] = await Promise.all([load("measurements"), one("settings")]);
    const list = stored.measurements.filter((x) => x.record.information?.statistics).sort((a, b) => Date.parse(b.record.timestamp) - Date.parse(a.record.timestamp));
    const units = { weight: kg(settings?.unit) };
    for (const { record } of [...list].reverse()) Object.assign(units, record.units);
    const items = [...new Set(["weight", "body_fat", ...list.flatMap((x) => x.record.information.statistics.map((s) => s.name))])];
    units.body_fat ??= "%";

    const form = make("div.card.mb"), charts = make("div"), rows = make("div");
    let editing = null;
    function drawForm() {
      const at = make("input", { type: "datetime-local", value: local(editing?.record.timestamp || Date.now()) });
      const values = new Map((editing?.record.information.statistics || []).map((s) => [s.name, s.value]));
      const box = make("div.fit-form"), error = make("div.fit-error", { role: "alert" }), comment = make("input", { value: editing?.record.comment || "" });
      const inputs = [];
      const add = (n) => { const i = make("input", { type: "number", step: "any", value: values.get(n) ?? "" }); inputs.push([n, i]); box.append(field(itemName(n) + (units[n] ? ` (${units[n]})` : ""), i)); return i; };
      box.append(field(t("date"), at));
      items.forEach(add);
      const other = make("input", { placeholder: t("item"), "aria-label": t("item"), style: "width:12rem" });
      const save = async () => {
        const statistics = inputs.filter(([, i]) => i.value !== "").map(([name, i]) => ({ name, value: i.value }));
        if (!statistics.length || !at.value) { error.textContent = t("need_value"); return; }
        // the moment is the key; an unchanged one keeps its seconds
        const same = editing && at.value === local(editing.record.timestamp);
        const timestamp = same ? editing.record.timestamp : moment(new Date(at.value));
        const key = same ? editing.key : "measurements:" + timestamp;
        const before = !same && list.find((x) => x.key === key);
        const record = { ...(before || editing)?.record, timestamp, comment: comment.value || undefined };
        record.units = Object.fromEntries(statistics.filter((s) => units[s.name]).map((s) => [s.name, units[s.name]]));
        record.information = { assets: { s3_images: [], s3_videos: [], remote_images: [], remote_videos: [] }, ...record.information,
          statistics: before ? [...before.record.information.statistics.filter((s) => !statistics.some((x) => x.name === s.name)), ...statistics] : statistics };
        try {
          await ikki.data.set(key, record);
          if (editing && !same) await ikki.data.delete(editing.key);
          el.replaceChildren();
          await measurementPage(el);
        } catch (e) { ikki.say(""); }
      };
      form.replaceChildren(box, make("div.row.mb", {}, other, button(".outline", t("add_item"), () => { const n = other.value.trim().toLowerCase().replace(/\s+/g, "_"); if (n && !items.includes(n)) { items.push(n); other.value = ""; add(n).focus(); } })),
        field(t("comment"), comment), error, make("div.row", {}, button("", t("save"), save), editing && button(".outline", t("cancel"), () => { editing = null; drawForm(); })));
    }
    drawForm();
    for (const n of items) {
      const points = [...list].reverse().flatMap(({ record }) => record.information.statistics.filter((s) => s.name === n && num(s.value) !== null).map((s) => [Date.parse(record.timestamp), num(s.value)]));
      const drawn = chart(points, itemName(n));
      if (drawn) charts.append(make("h3.mt", {}, itemName(n) + (units[n] ? ` (${units[n]})` : "")), make("div.card", {}, drawn));
    }
    longList(rows, list, (x) => make("div.card", {}, make("div.row.between", {}, make("strong", {}, x.record.name ? `${x.record.name} · ${day(x.record.timestamp)}` : day(x.record.timestamp)),
      make("div.row", {}, button(".subtle.sm", t("edit"), () => { editing = x; drawForm(); form.scrollIntoView({ block: "center" }); }), button(".subtle.sm", t("remove"), () => removeWithUndo(x.key, x.record, "/measurements").catch(() => ikki.say(""))))),
      facts(x.record.information.statistics.map((s) => `${itemName(s.name)} ${number(num(s.value) ?? 0)}${units[s.name] ? " " + units[s.name] : ""}`)), x.record.comment ? make("div.small", {}, x.record.comment) : "", photos(x.record.information.assets)));
    el.append(form, charts, make("h3.mt", {}, t("history")), rows);
  }

  // ----

  async function page(el, { path, query }) {
    const [kind = "workouts", id, action] = path.split("/").filter(Boolean);
    const body = make("div");
    el.replaceChildren(make("nav.tabs.fit-nav", {}, PAGES.map((p) => make("a" + (p === kind ? ".active" : ""), { href: `${root}/${p}` }, t(p)))), body);
    offerUndo();
    if (kind === "measurements") return measurementPage(body);
    if (kind === "exercises") {
      const one = query.get("id");
      return id === "new" ? exerciseEditor(body) : !one ? exerciseList(body) : query.has("edit") ? exerciseEditor(body, one) : exercisePage(body, one);
    }
    if (kind !== "workouts" && kind !== "templates") return body.append(make("p.dim", {}, t("not_found")));
    if (id === "new" || action === "edit") return editor(body, kind, id === "new" ? null : id, query);
    return id ? workoutPage(body, kind, id) : kind === "templates" ? templateList(body) : workoutList(body);
  }
  ikki.page("log", page);
}
