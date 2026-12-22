// Small helpers: navigation drawer, dialogs, tabs, spoilers, theme.
(function () {
  document.addEventListener("click", function (e) {
    var t = e.target.closest("[data-open]");
    if (t) { e.preventDefault(); var d = document.getElementById(t.dataset.open); if (d) d.showModal(); return; }
    t = e.target.closest("[data-close]");
    if (t) { e.preventDefault(); t.closest("dialog").close(); return; }
    t = e.target.closest("[data-nav]");
    if (t) { e.preventDefault(); document.querySelector(".nav").classList.toggle("open"); return; }
    t = e.target.closest(".spoiler");
    if (t) { t.classList.add("shown"); return; }
    t = e.target.closest("[data-confirm]");
    if (t) { e.preventDefault(); ask(t); return; }
    t = e.target.closest(".tabs a[data-tab]");
    if (t) {
      e.preventDefault();
      showTab(t.dataset.tab);
      history.replaceState(null, "", "#" + t.dataset.tab);
    }
  });
  function showTab(name) {
    var found = false;
    document.querySelectorAll(".tabs a[data-tab]").forEach(function (a) {
      var on = a.dataset.tab === name; a.classList.toggle("active", on); if (on) found = true;
    });
    if (!found) return;
    document.querySelectorAll(".tabpanel").forEach(function (p) { p.classList.toggle("active", p.id === "tab-" + name); });
  }
  if (location.hash) showTab(location.hash.slice(1));
  // ask on the page before a button that deletes, then send its form
  function ask(button) {
    var d = document.getElementById("dlg-confirm"), ok = d.querySelector("[data-ok]");
    d.querySelector("p").textContent = button.dataset.confirm;
    ok.onclick = function () { d.close(); button.form.requestSubmit(button); };
    d.showModal();
  }
  // hours with a decimal point are the whole time: empty the minutes to show it
  document.addEventListener("input", function (e) {
    if (e.target.name !== "hours" || !/[.．]/.test(e.target.value)) return;
    var m = e.target.parentNode.querySelector("input[name=minutes]");
    if (m) m.value = "";
  });
  // the memo on a work's page also saves itself when the field is left
  document.addEventListener("change", function (e) {
    var f = e.target.closest("form.memo");
    if (f) fetch(f.getAttribute("action").replace(/memo$/, "quick"),
      { method: "POST", body: new URLSearchParams({ do: "memo", value: e.target.value }), keepalive: true });
  });
  // add a field row in collection templates
  document.addEventListener("click", function (e) {
    var t = e.target.closest("[data-add-field]");
    if (!t) return;
    e.preventDefault();
    var tpl = document.getElementById(t.dataset.addField);
    t.parentNode.insertBefore(tpl.content.cloneNode(true), t);
  });
  if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js").catch(function () {});
})();
