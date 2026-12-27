// What server.js finds. native is what jsrun.go gives; the script never sees it.
(function (native) {
  "use strict";
  const handlers = new Map();

  const ask = (what, args, body) =>
    new Promise((ok, no) => native.ask(what, JSON.stringify(args), body, (value, body) => ok({ value: value === undefined ? undefined : JSON.parse(value), body }), no));

  // ---- the parts of the web platform that a script needs ----

  class URLSearchParams {
    #list = [];
    constructor(from = "") {
      if (typeof from === "string") {
        for (const part of from.replace(/^\?/, "").split("&")) {
          if (!part) continue;
          const at = part.indexOf("=");
          const text = (s) => {
            s = s.replace(/\+/g, " ");
            try { return decodeURIComponent(s); } catch { return s; }
          };
          this.append(text(at < 0 ? part : part.slice(0, at)), at < 0 ? "" : text(part.slice(at + 1)));
        }
      } else {
        for (const [k, v] of typeof from[Symbol.iterator] === "function" ? from : Object.entries(from)) this.append(k, v);
      }
    }
    append(k, v) { this.#list.push([String(k), String(v)]); }
    delete(k) { this.#list = this.#list.filter((x) => x[0] !== k); }
    get(k) { const x = this.#list.find((x) => x[0] === k); return x ? x[1] : null; }
    getAll(k) { return this.#list.filter((x) => x[0] === k).map((x) => x[1]); }
    has(k) { return this.#list.some((x) => x[0] === k); }
    set(k, v) {
      const at = this.#list.findIndex((x) => x[0] === k);
      if (at < 0) return this.append(k, v);
      this.#list[at][1] = String(v);
      this.#list = this.#list.filter((x, i) => i <= at || x[0] !== k);
    }
    forEach(f) { for (const [k, v] of this.#list) f(v, k, this); }
    entries() { return this.#list.map((x) => [...x])[Symbol.iterator](); }
    keys() { return this.#list.map((x) => x[0])[Symbol.iterator](); }
    values() { return this.#list.map((x) => x[1])[Symbol.iterator](); }
    [Symbol.iterator]() { return this.entries(); }
    toString() {
      const text = (s) => encodeURIComponent(s).replace(/%20/g, "+").replace(/[!'()~]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase());
      return this.#list.map(([k, v]) => text(k) + "=" + text(v)).join("&");
    }
  }

  class URL {
    constructor(url, base) {
      const u = native.url(String(url), base === undefined ? "" : String(base));
      if (!u) throw new TypeError("Invalid URL: " + url);
      this.protocol = u.protocol;
      this.hostname = u.hostname;
      this.port = u.port;
      this.pathname = u.pathname;
      this.hash = u.hash;
      this.searchParams = new URLSearchParams(u.search);
    }
    get host() { return this.hostname + (this.port ? ":" + this.port : ""); }
    get origin() { return this.protocol + "//" + this.host; }
    get search() { const s = String(this.searchParams); return s && "?" + s; }
    set search(s) { this.searchParams = new URLSearchParams(String(s)); }
    get href() { return this.origin + this.pathname + this.search + this.hash; }
    toString() { return this.href; }
    toJSON() { return this.href; }
  }

  class Headers {
    #map = new Map();
    constructor(from = {}) {
      for (const [k, v] of typeof from[Symbol.iterator] === "function" ? from : Object.entries(from)) if (v !== undefined && v !== null) this.set(k, v);
    }
    get(k) { return this.#map.get(String(k).toLowerCase()) ?? null; }
    has(k) { return this.#map.has(String(k).toLowerCase()); }
    set(k, v) { this.#map.set(String(k).toLowerCase(), String(v)); }
    delete(k) { this.#map.delete(String(k).toLowerCase()); }
    forEach(f) { this.#map.forEach((v, k) => f(v, k, this)); }
    entries() { return this.#map.entries(); }
    [Symbol.iterator]() { return this.entries(); }
  }

  class Response {
    #body;
    constructor(value, body) {
      this.#body = body;
      this.status = value.status;
      this.ok = value.status >= 200 && value.status < 300;
      this.url = value.url;
      this.headers = new Headers(value.headers);
    }
    async text() { return this.#body.text(); }
    async json() { return JSON.parse(this.#body.text()); }
    async arrayBuffer() { return this.#body.buffer(); }
  }

  const fetch = async (url, { method = "GET", headers, body, redirect } = {}) => {
    const h = new Headers(headers);
    if (body instanceof URLSearchParams) {
      if (!h.has("content-type")) h.set("content-type", "application/x-www-form-urlencoded;charset=UTF-8");
      body = String(body);
    } else if (body !== undefined && body !== null && typeof body !== "string" && !(body instanceof ArrayBuffer) && !ArrayBuffer.isView(body)) {
      throw new TypeError("fetch: the body must be text, bytes or URLSearchParams");
    }
    const a = await ask("fetch", { url: String(url), method: String(method).toUpperCase(), headers: Object.fromEntries(h), redirect }, body ?? undefined);
    return new Response(a.value, a.body);
  };

  class TextEncoder {
    encode(s = "") { return new Uint8Array(native.encode(String(s))); }
  }
  class TextDecoder {
    constructor(label = "utf-8") { this.encoding = String(label).toLowerCase(); }
    decode(b) { return b === undefined ? "" : native.decode(b, this.encoding); }
  }

  const show = (x) => {
    if (typeof x === "string") return x;
    if (x instanceof Error) return x.stack || String(x);
    try { return JSON.stringify(x) ?? String(x); } catch { return String(x); }
  };
  const log = (...xs) => native.log(xs.map(show).join(" "));

  Object.assign(globalThis, {
    URL, URLSearchParams, Headers, Response, TextEncoder, TextDecoder, fetch,
    atob: native.atob, btoa: native.btoa,
    setTimeout: (f, ms = 0, ...args) => native.setTimeout(() => f(...args), Number(ms) || 0),
    clearTimeout: (id) => native.clearTimeout(Number(id) || 0),
    console: { log, info: log, debug: log, warn: log, error: log },
  });

  // ---- ikki ----

  // scope is 0 for what all of the plugin shares, or the call whose user is meant
  const keep = (scope) => Object.freeze({
    get: async (key) => (await ask("data.get", { scope, key: String(key) })).value,
    set: async (key, value) => { await ask("data.set", { scope, key: String(key), value: value === undefined ? null : value }); },
    delete: async (key) => { await ask("data.delete", { scope, key: String(key) }); },
    all: async (prefix = "") => (await ask("data.all", { scope, key: prefix })).value,
  });

  const on = (kind, name, f) => {
    if (typeof f !== "function") throw new TypeError(`${kind} ${name}: a function is needed`);
    handlers.set(kind + " " + name, f);
  };

  const ikki = Object.freeze({
    version: native.version,
    lang: native.lang,
    settings: Object.freeze(JSON.parse(native.settings)),
    data: keep(0),
    source(id, { search, details, group, person }) {
      on("search", id, search);
      on("details", id, details);
      if (group) on("group", id, group);
      if (person) on("person", id, person);
    },
    integration(id, f) {
      const { login, run } = typeof f === "function" ? { run: f } : f;
      on("integration", id, run);
      if (login) on("login", id, login);
    },
    importer: (id, f) => on("import", id, f),
    notification: (id, f) => on("notification", id, f),
    method: (name, f) => on("method", name, f),
    text: native.text,
    hash: native.hash,
    // json fetches and reads JSON; an answer that is not a success is an error.
    async json(url, { body, headers, ...rest } = {}) {
      const h = new Headers(headers);
      if (!h.has("accept")) h.set("accept", "application/json");
      if (body && typeof body === "object" && !(body instanceof URLSearchParams)) {
        if (!h.has("content-type")) h.set("content-type", "application/json");
        body = JSON.stringify(body);
        rest.method ??= "POST";
      }
      const r = await fetch(url, { ...rest, headers: h, body });
      if (!r.ok) {
        const e = new Error(`${String(url).split("?")[0]}: ${r.status} ${(await r.text()).slice(0, 200).trim()}`.trim());
        e.status = r.status;
        e.retry_after = Number(r.headers.get("retry-after")) || 0;
        throw e;
      }
      return r.json();
    },
  });
  Object.defineProperty(globalThis, "ikki", { value: ikki, enumerable: true });

  // run calls a function of the script. id is the call's: its user's data is behind it.
  // ok gets JSON; no gets a message, a status and a wait.
  return (id, kind, name, args, file, ok, no) => {
    const f = handlers.get(kind + " " + name);
    if (!f) return no(`server.js has no ${kind} "${name}"`, ["group", "person", "method"].includes(kind) ? 404 : 0, 0, "");
    (async () => {
      args = JSON.parse(args);
      if (file) args.file = { text: async () => file.text(), arrayBuffer: async () => file.buffer() };
      if (args.session !== undefined) args.keep = async (session) => { await ask("session.keep", { scope: id, value: session ?? null }); };
      const v = kind === "method" ? await f(args.args, { user: args.user, data: keep(id) }) : await f(args);
      return JSON.stringify(v === undefined ? null : v) ?? "null";
    })().then(ok, (e) => {
      const isError = e !== null && typeof e === "object";
      no(isError && e.message ? String(e.message) : show(e), Number(isError && e.status) || 0, Number(isError && e.retry_after) || 0, isError && e.stack ? String(e.stack) : "");
    });
  };
})
