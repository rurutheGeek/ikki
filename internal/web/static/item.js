// The records on a work's page: every press is saved at once, and only the parts
// marked data-live are replaced, so the page stays where it is.
(function () {
  var mine = document.getElementById("mine");
  if (!mine) return;
  var url = "/item/" + encodeURIComponent(mine.dataset.item) + "/quick", queue = Promise.resolve();

  function send(fields) {
    fields.view = "item";
    queue = queue.then(function () {
      return fetch(url, { method: "POST", body: new URLSearchParams(fields) }).then(function (r) {
        if (r.redirected) { location.reload(); throw new Error("signed out"); }
        if (!r.ok) throw new Error(r.status);
        var message = decodeURIComponent(r.headers.get("X-Ikki-Message") || ""), token = r.headers.get("X-Ikki-Undo");
        return r.text().then(function (html) {
          swap(html);
          if (message) window.ikkiSay(message, token, function (t) { send({ do: "undo", token: t }); });
        });
      }).catch(function () { window.ikkiSay(""); });
    });
  }
  // what is being typed or edited is left alone until it is saved
  function inUse(el) {
    var a = document.activeElement;
    if (el === mine) return el.contains(a) && a.matches("input") && a.value !== a.defaultValue && a.value !== a.dataset.sent;
    return !!el.querySelector("details[open]") || Array.prototype.some.call(el.querySelectorAll("input:not([type=hidden]), textarea"), function (i) {
      return i.value !== i.defaultValue;
    });
  }
  function nameOf(el) {
    if (el.name) return '[name="' + el.name + '"]';
    return el.dataset.do ? '[data-do="' + el.dataset.do + '"][data-value="' + el.dataset.value + '"]' : null;
  }
  function swap(html) {
    var page = new DOMParser().parseFromString(html, "text/html");
    document.querySelectorAll("[data-live]").forEach(function (el) {
      var fresh = page.getElementById(el.id);
      if (!fresh || inUse(el)) return;
      var again = el.contains(document.activeElement) && nameOf(document.activeElement);
      el.replaceChildren.apply(el, Array.from(fresh.childNodes));
      if (again) { var f = el.querySelector(again); if (f) f.focus({ preventScroll: true }); }
    });
  }

  document.addEventListener("click", function (e) {
    var b = e.target.closest("button[data-do]");
    if (!b || b.closest("#quick")) return;
    e.preventDefault();
    var fields = { do: b.dataset.do };
    if (b.dataset.value) fields.value = b.dataset.value;
    new URLSearchParams(b.dataset.fields || "").forEach(function (v, k) { fields[k] = v; });
    send(fields);
  });
  mine.addEventListener("change", function (e) {
    var i = e.target;
    i.dataset.sent = i.value;
    if (i.dataset.do === "rate") { // empty takes the rating off, as pressing it again does
      if (i.value || i.defaultValue) send({ do: "rate", value: i.value || i.defaultValue });
      return;
    }
    var fields = { do: "progress" };
    new FormData(i.form).forEach(function (v, k) { fields[k] = v; });
    send(fields);
  });
  mine.addEventListener("submit", function (e) { e.preventDefault(); });
})();
