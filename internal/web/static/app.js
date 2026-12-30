// Small helpers: dialogs, tabs, spoilers, theme. The side menu is in nav.js.
(function () {
  document.addEventListener("click", function (e) {
    var t = e.target.closest("[data-open]");
    if (t) { e.preventDefault(); var d = document.getElementById(t.dataset.open); if (d) d.showModal(); return; }
    t = e.target.closest("[data-close]");
    if (t) { e.preventDefault(); t.closest("dialog").close(); return; }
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
  document.addEventListener("change", function (e) { // a choice applies at once
    if (e.target.matches("form[data-auto] :is(select, [type=checkbox])")) e.target.form.requestSubmit();
  });
  function showTab(name) {
    var found = false;
    document.querySelectorAll(".tabs a[data-tab]").forEach(function (a) {
      var on = a.dataset.tab === name; a.classList.toggle("active", on); if (on) found = true;
    });
    if (!found) { // a review: open the tab it is on
      var el = name && document.getElementById(name), panel = el && el.closest(".tabpanel:not(.active)");
      if (panel) { showTab(panel.id.slice(4)); el.scrollIntoView(); }
      return;
    }
    document.querySelectorAll(".tabpanel").forEach(function (p) { p.classList.toggle("active", p.id === "tab-" + name); });
  }
  document.querySelectorAll("dialog[data-now]").forEach(function (d) { d.showModal(); });
  if (location.hash) showTab(location.hash.slice(1));
  window.addEventListener("hashchange", function () { showTab(location.hash.slice(1)); });
  // a long description opens and closes
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-unclamp]");
    if (!b) return;
    b.previousElementSibling.classList.toggle("clamp");
    var words = b.textContent;
    b.textContent = b.dataset.less;
    b.dataset.less = words;
  });
  // reviews of one height: the button shows where something is cut off
  var folds = document.querySelectorAll(".fold");
  function fold() {
    folds.forEach(function (f) {
      if (f.classList.contains("open")) return;
      var inner = f.querySelector(".fold-in"), cut = inner.scrollHeight > inner.clientHeight + 1;
      f.classList.toggle("more", cut);
      f.querySelector("[data-fold]").hidden = !cut;
    });
  }
  if (folds.length) { fold(); window.addEventListener("resize", fold); }
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-fold]");
    if (!b) return;
    var open = b.closest(".fold").classList.toggle("open"), words = b.textContent;
    b.textContent = b.dataset.less;
    b.dataset.less = words;
    b.setAttribute("aria-expanded", open);
  });
  // the search of everything: ask for all kinds at once, but add the rows from
  // the top down, so that nothing already on the page moves
  var found = document.querySelector("[data-search]");
  if (found) (function () {
    var pending = found.querySelector("[data-pending]"), some = false;
    var parts = found.dataset.lots.split(",").filter(Boolean).map(function (lot) {
      return fetch("/search/" + lot + "?q=" + encodeURIComponent(found.dataset.search)).then(function (r) {
        return r.status === 200 ? r.text() : "";
      }).catch(function () { return ""; });
    });
    parts.reduce(function (before, part) {
      return before.then(function () { return part; }).then(function (html) {
        if (!html) return;
        some = true;
        pending.insertAdjacentHTML("beforebegin", html);
      });
    }, Promise.resolve()).then(function () {
      pending.hidden = true;
      found.querySelector("[data-none]").hidden = some;
    });
  })();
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

  // fields with rows, such as what was ordered and its price
  function sumRows(box) {
    var out = box.querySelector("[data-row-sum]"), first = box.querySelector("[data-number]");
    if (!out || !first) return;
    var total = 0;
    box.querySelectorAll('[name="' + first.name + '"]').forEach(function (i) {
      total += parseFloat(i.value.normalize("NFKC").replace(/[,\s]/g, "")) || 0;
    });
    out.textContent = (Math.round(total * 100) / 100).toLocaleString(document.documentElement.lang || undefined) + first.dataset.number;
  }
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-row-add], [data-row-remove]");
    if (!b) return;
    var box = b.closest("[data-rows]"), row = b.closest(".cells");
    if (!row) {
      var tpl = box.querySelector("template");
      tpl.before(tpl.content.cloneNode(true));
      tpl.previousElementSibling.querySelector("input").focus();
    } else if (box.querySelectorAll(".cells").length > 1) {
      row.remove();
    } else {
      row.querySelectorAll("input").forEach(function (i) { i.value = ""; });
    }
    sumRows(box);
  });
  document.addEventListener("input", function (e) {
    var box = e.target.closest("[data-rows]");
    if (box) sumRows(box);
  });
  document.querySelectorAll("[data-rows]").forEach(sumRows);
  if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js").catch(function () {});
})();
