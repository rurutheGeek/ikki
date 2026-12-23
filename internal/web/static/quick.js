// The quick menu of a card: right click, long press, or its button.
(function () {
  var dlg = document.getElementById("quick");
  if (location.hash === "#record") {
    var rec = document.getElementById("dlg-seen");
    if (rec) rec.showModal();
  }
  if (!dlg) return;
  var title = dlg.querySelector(".q-title"), content = dlg.querySelector(".q-content");
  var toast = document.getElementById("quick-toast");
  var lines = [dlg.querySelector(".q-status"), toast];
  var sheet = window.matchMedia("(max-width: 600px)");
  var card = '.poster[data-item]';
  var item = null, at = { x: 0, y: 0 }, seq = 0, busy = false;
  // armed: false until a new press inside the menu, so that lifting the finger
  // after a long press cannot choose anything.
  var armed = true, swallow = false, press = null, pointer = "mouse";
  var undo = null, toastTimer = 0;
  // requests go out one after another, so a memo being saved cannot be
  // overtaken by the button pressed right after it
  var queue = Promise.resolve(), pending = 0;

  function cardOf(el) {
    if (!el || !el.closest) return null;
    var b = el.closest("[data-quick]");
    return b ? b.parentNode.querySelector(card) : el.closest(card);
  }
  function say(message, token, target) {
    undo = token ? { token: token, item: target } : null;
    lines.forEach(function (l) {
      l.querySelector("span").textContent = message;
      l.querySelector("button").hidden = !token;
    });
  }
  function showToast() {
    if (!toast.querySelector("span").textContent) return;
    toast.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toast.hidden = true; }, 8000);
  }
  function place() {
    if (sheet.matches) { dlg.style.left = dlg.style.top = ""; return; }
    var r = dlg.getBoundingClientRect();
    dlg.style.left = Math.max(8, Math.min(at.x, window.innerWidth - r.width - 8)) + "px";
    dlg.style.top = Math.max(8, Math.min(at.y, window.innerHeight - r.height - 8)) + "px";
  }
  // a search result that nothing was chosen on yet has no ID, and its menu
  // comes from the address it opens
  function urlOf(el) {
    var id = el.dataset.item;
    return id ? "/item/" + encodeURIComponent(id) + "/quick" : el.getAttribute("href").replace(/^\/open\?/, "/open/quick?");
  }
  function open(el, x, y, byTouch) {
    flush();
    item = el;
    at = { x: x, y: y };
    armed = !byTouch;
    var t = el.querySelector(".title");
    title.textContent = t ? t.textContent : "";
    content.innerHTML = "";
    say("", null);
    toast.hidden = true;
    if (!dlg.open) dlg.showModal();
    place();
    request(item, null);
  }
  // a memo is saved without holding up the buttons, and survives leaving the page
  function request(target, form, memo) {
    var quiet = !!memo;
    if (!quiet) { busy = true; pending++; content.classList.add("busy"); }
    queue = queue.then(function () {
      var options = form ? { method: "POST", body: new URLSearchParams(form), keepalive: quiet } : {};
      return fetch(urlOf(target), options)
        .then(function (r) {
          if (r.redirected) { location.reload(); throw new Error("signed out"); }
          if (!r.ok) throw new Error(r.status);
          return r.text();
        })
        .then(function (html) { show(target, html, !!form, quiet); })
        .catch(function () {
          if (memo) memo.failed();
          if (target !== item && dlg.open) return;
          say(dlg.dataset.failed, null);
          if (!dlg.open) showToast();
        })
        .finally(function () {
          if (quiet) return;
          busy = --pending > 0;
          if (!busy) content.classList.remove("busy");
        });
    });
  }
  function flush() {
    var t = content.querySelector("textarea");
    if (!t || t.value === t.defaultValue) return;
    var before = t.defaultValue;
    t.defaultValue = t.value;
    request(item, { do: "memo", value: t.value }, { failed: function () { t.defaultValue = before; } });
  }
  function show(target, html, saved, quiet) {
    var box = document.createElement("div");
    box.innerHTML = html;
    var body = box.querySelector(".q-body");
    var id = body && body.dataset.item;
    if (id && !target.dataset.item) { // the first choice stored it
      target.dataset.item = id;
      target.href = "/item/" + id;
    }
    var marks = box.querySelector("template[data-marks]");
    if (saved && marks) {
      document.querySelectorAll(card).forEach(function (el) {
        var same = el === target || (id && el.dataset.item === id);
        var m = same && el.querySelector(".marks:not([data-keep])");
        if (m) m.innerHTML = marks.innerHTML;
      });
    }
    var result = box.querySelector("[data-result]");
    var where = box.querySelector("template[data-at]");
    if (saved && where) document.querySelectorAll(".poster-wrap").forEach(function (w) {
      var c = w.querySelector(card), at = w.querySelector("[data-step]");
      if (at && c && id && c.dataset.item === id) at.textContent = where.content.textContent;
    });
    if (saved && result && result.dataset.message && (target === item || !dlg.open)) say(result.dataset.message, result.dataset.undo, target);
    if (target !== item) { if (!dlg.open && saved) showToast(); return; }
    // a saved memo changes nothing in the menu, and redrawing it could swallow
    // the press of a button that is just happening
    if (quiet) { if (!dlg.open) showToast(); return; }
    var f = document.activeElement, again = f && content.contains(f) && f.dataset.do ?
      '[data-do="' + f.dataset.do + '"][data-value="' + f.dataset.value + '"]' : null;
    // never throw away what is being typed
    var typed = content.querySelector("textarea"), typing = typed && typed === document.activeElement;
    var keep = typed && typed.value !== typed.defaultValue;
    content.replaceChildren(body);
    var fresh = content.querySelector("textarea");
    if (keep) fresh.replaceWith(typed);
    if (typing) { var t = keep ? typed : fresh; t.focus(); if (!keep) t.setSelectionRange(t.value.length, t.value.length); }
    if (again) { var b = content.querySelector(again); if (b) b.focus(); }
    if (dlg.open) place(); else if (saved) showToast();
  }
  function act(form) { if (!busy) request(item, form); }

  content.addEventListener("click", function (e) {
    var b = e.target.closest("button[data-do]");
    if (!b || (!armed && e.detail > 0)) return;
    e.preventDefault();
    act({ do: b.dataset.do, value: b.dataset.value });
  });
  content.addEventListener("change", function (e) { if (e.target.name === "memo") flush(); });
  window.addEventListener("pagehide", flush);
  content.addEventListener("submit", function (e) {
    e.preventDefault();
    act({ do: "rate", value: e.target.elements.value.value });
  });
  lines.forEach(function (l) {
    l.querySelector("button").addEventListener("click", function () {
      if (undo && undo.run) { undo.run(undo.token); return; }
      if (undo && !busy) request(undo.item, { do: "undo", token: undo.token });
    });
  });
  dlg.addEventListener("pointerdown", function () { armed = true; });
  dlg.addEventListener("click", function (e) { if (e.target === dlg && armed) dlg.close(); });
  dlg.addEventListener("close", function () { flush(); if (undo) showToast(); });

  function cancelPress() { if (press) { clearTimeout(press.timer); press = null; } }
  document.addEventListener("pointerdown", function (e) {
    pointer = e.pointerType;
    swallow = false;
    cancelPress();
    var el = e.pointerType === "touch" && !dlg.open && !e.target.closest("[data-quick]") && cardOf(e.target);
    if (!el) return;
    var x = e.clientX, y = e.clientY;
    press = { x: x, y: y, timer: setTimeout(function () { press = null; swallow = true; open(el, x, y, true); }, 500) };
  });
  document.addEventListener("pointermove", function (e) {
    if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) cancelPress();
  });
  document.addEventListener("pointerup", cancelPress);
  document.addEventListener("pointercancel", cancelPress);
  document.addEventListener("contextmenu", function (e) {
    if (e.target.closest && e.target.closest("textarea, input")) return; // paste and the like
    if (dlg.open) {
      e.preventDefault();
      if (e.target !== dlg || !armed || pointer === "touch") return;
      dlg.close();
      var under = cardOf(document.elementFromPoint(e.clientX, e.clientY));
      if (under) open(under, e.clientX, e.clientY, false);
      return;
    }
    var el = cardOf(e.target);
    if (!el || (e.shiftKey && e.button === 2)) return; // Shift keeps the browser's menu
    e.preventDefault();
    cancelPress();
    swallow = pointer === "touch";
    open(el, e.clientX, e.clientY, pointer === "touch");
  });
  // the page of a work reports with the same message
  window.ikkiSay = function (message, token, run) {
    say(message || dlg.dataset.failed, token || null, null);
    if (undo) undo.run = run;
    showToast();
  };
  showToast(); // a message the page came with
  document.addEventListener("click", function (e) {
    var step = e.target.closest("[data-next]");
    if (step) { request(cardOf(step.closest(".poster-wrap").querySelector(card)), { do: "next" }); return; }
    var b = e.target.closest("[data-quick]");
    if (b) {
      var r = b.getBoundingClientRect();
      open(cardOf(b), r.left, r.bottom + 4, false);
      return;
    }
    if (swallow && e.target.closest(card)) { e.preventDefault(); swallow = false; }
  }, true);
})();
