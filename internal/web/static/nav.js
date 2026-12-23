// The side menu: drag its edge to resize or close it, Ctrl+B (⌘B on a Mac) to
// close and open it. Loaded in <head>, so the page is laid out with the saved
// width from the start. Width and state are kept per browser.
(function () {
  var root = document.documentElement, narrow = window.matchMedia("(max-width: 800px)");
  var MIN = 180, MAX = 420, SHUT = 120;
  function get(k) { try { return localStorage.getItem("ikki.nav." + k); } catch (e) { return null; } }
  function set(k, v) { try { localStorage.setItem("ikki.nav." + k, v); } catch (e) {} }
  function width(w) {
    root.style.setProperty("--nav-w", Math.round(Math.max(MIN, Math.min(w, MAX, window.innerWidth / 2))) + "px");
  }
  function closed() { return root.classList.contains("nav-closed"); }
  function close(v) { root.classList.toggle("nav-closed", v); }
  function menu() { return document.querySelector(".nav"); }
  function drawerOpen() { var n = menu(); return narrow.matches && n && n.classList.contains("open"); }
  function toggle() {
    if (narrow.matches) { menu().classList.toggle("open"); return; }
    close(!closed());
    set("closed", closed() ? "1" : "");
  }

  if (+get("width")) width(+get("width"));
  close(get("closed") === "1");

  document.addEventListener("keydown", function (e) {
    var mac = /Mac|iP/.test(navigator.platform);
    var mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
    if (!mod || e.shiftKey || e.altKey || e.key.toLowerCase() !== "b" || !menu() || document.querySelector("dialog[open]")) return;
    e.preventDefault();
    if (!e.repeat) toggle();
  });
  // "/" goes to the search box
  document.addEventListener("keydown", function (e) {
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey || !menu() || document.querySelector("dialog[open]")) return;
    if (e.target.closest("input, textarea, select, [contenteditable]")) return;
    e.preventDefault();
    var box = Array.prototype.find.call(document.querySelectorAll("[data-find]"), function (i) { return i.offsetParent; });
    if (box) box.focus(); else location.href = "/search";
  });
  document.addEventListener("click", function (e) {
    if (e.target.closest("[data-nav]")) { e.preventDefault(); toggle(); return; }
    // on a phone, a tap outside puts the drawer away and does nothing else
    if (drawerOpen() && !menu().contains(e.target)) {
      e.preventDefault();
      e.stopImmediatePropagation();
      menu().classList.remove("open");
    }
  }, true);

  var drag = null, swipe = null;
  document.addEventListener("pointerdown", function (e) {
    var h = e.target.closest(".nav-handle");
    if (h && e.button === 0) {
      e.preventDefault();
      h.setPointerCapture(e.pointerId);
      drag = { x: e.clientX, moved: false };
      root.classList.add("nav-resizing");
    } else if (e.pointerType === "touch" && drawerOpen() && menu().contains(e.target)) {
      swipe = { x: e.clientX, y: e.clientY };
    }
  });
  document.addEventListener("pointermove", function (e) {
    if (!drag) return;
    if (Math.abs(e.clientX - drag.x) > 3) drag.moved = true;
    if (!drag.moved) return;
    close(e.clientX < SHUT);
    if (!closed()) width(e.clientX);
  });
  function drop(e) {
    if (swipe && e.clientX - swipe.x < -50 && Math.abs(e.clientY - swipe.y) < 60) menu().classList.remove("open");
    swipe = null;
    if (!drag) return;
    if (!drag.moved && closed()) close(false); // a click on the edge opens it
    drag = null;
    root.classList.remove("nav-resizing");
    set("closed", closed() ? "1" : "");
    set("width", parseInt(root.style.getPropertyValue("--nav-w"), 10) || "");
  }
  document.addEventListener("pointerup", drop);
  document.addEventListener("pointercancel", drop);
})();
