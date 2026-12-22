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
  function open(el, x, y, byTouch) {
    item = el.dataset.item;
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
  function request(target, form) {
    var mine = ++seq;
    busy = true;
    content.classList.add("busy");
    fetch("/item/" + encodeURIComponent(target) + "/quick", form ? { method: "POST", body: new URLSearchParams(form) } : {})
      .then(function (r) {
        if (r.redirected) { location.reload(); throw new Error("signed out"); }
        if (!r.ok) throw new Error(r.status);
        return r.text();
      })
      .then(function (html) { if (mine === seq) show(target, html, !!form); })
      .catch(function () {
        if (mine !== seq) return;
        say(dlg.dataset.failed, null);
        if (!dlg.open) showToast();
      })
      .finally(function () {
        if (mine !== seq) return;
        busy = false;
        content.classList.remove("busy");
      });
  }
  function show(target, html, saved) {
    var box = document.createElement("div");
    box.innerHTML = html;
    var marks = box.querySelector("template[data-marks]");
    if (saved && marks) {
      document.querySelectorAll(card).forEach(function (el) {
        var m = el.dataset.item === target && el.querySelector(".marks:not([data-keep])");
        if (m) m.innerHTML = marks.innerHTML;
      });
    }
    var result = box.querySelector("[data-result]");
    if (saved && result) say(result.dataset.message, result.dataset.undo, target);
    if (target !== item) return;
    var f = document.activeElement, again = f && content.contains(f) && f.dataset.do ?
      '[data-do="' + f.dataset.do + '"][data-value="' + f.dataset.value + '"]' : null;
    var body = box.querySelector(".q-body");
    content.replaceChildren(body);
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
  content.addEventListener("submit", function (e) {
    e.preventDefault();
    act({ do: "rate", value: e.target.elements.value.value });
  });
  lines.forEach(function (l) {
    l.querySelector("button").addEventListener("click", function () {
      if (undo && !busy) request(undo.item, { do: "undo", token: undo.token });
    });
  });
  dlg.addEventListener("pointerdown", function () { armed = true; });
  dlg.addEventListener("click", function (e) { if (e.target === dlg && armed) dlg.close(); });
  dlg.addEventListener("close", function () { if (undo) showToast(); });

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
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-quick]");
    if (b) {
      var r = b.getBoundingClientRect();
      open(cardOf(b), r.left, r.bottom + 4, false);
      return;
    }
    if (swallow && e.target.closest(card)) { e.preventDefault(); swallow = false; }
  }, true);
})();
