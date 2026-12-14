// Site behaviour: theme toggle, mobile menu, OS detection on /telecharger/.
(function () {
  "use strict";
  var root = document.documentElement;

  // Theme toggle: flips between light and dark, remembering the choice.
  var toggle = document.querySelector(".theme-toggle");
  if (toggle) {
    var current = function () {
      var t = root.getAttribute("data-theme");
      if (t) return t;
      return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    };
    var label = function () { toggle.setAttribute("aria-pressed", String(current() === "dark")); };
    label();
    toggle.addEventListener("click", function () {
      var next = current() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("radex-theme", next); } catch (e) {}
      label();
    });
  }

  // Mobile navigation.
  var navBtn = document.querySelector(".nav-toggle");
  var nav = document.getElementById("site-nav");
  if (navBtn && nav) {
    navBtn.addEventListener("click", function () {
      var open = nav.classList.toggle("is-open");
      navBtn.setAttribute("aria-expanded", String(open));
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && nav.classList.contains("is-open")) {
        nav.classList.remove("is-open");
        navBtn.setAttribute("aria-expanded", "false");
        navBtn.focus();
      }
    });
  }

  // Feature explorer (riad): ARIA tabs with arrow keys, Home and End.
  document.querySelectorAll("[data-tabs]").forEach(function (box) {
    var tabs = Array.prototype.slice.call(box.querySelectorAll('[role="tab"]'));
    var list = box.querySelector('[role="tablist"]');
    var mq = window.matchMedia("(max-width: 900px)");
    var orient = function () { list.setAttribute("aria-orientation", mq.matches ? "horizontal" : "vertical"); };
    orient();
    if (mq.addEventListener) mq.addEventListener("change", orient);
    var select = function (tab, focus) {
      tabs.forEach(function (t) {
        var on = t === tab;
        t.setAttribute("aria-selected", String(on));
        t.tabIndex = on ? 0 : -1;
        var panel = document.getElementById(t.getAttribute("aria-controls"));
        if (panel) panel.classList.toggle("is-active", on);
      });
      if (focus) tab.focus();
      tab.scrollIntoView({ block: "nearest", inline: "nearest" });
    };
    tabs.forEach(function (tab, i) {
      tab.addEventListener("click", function () { select(tab, false); });
      tab.addEventListener("keydown", function (e) {
        var n = tabs.length, j = null;
        if (e.key === "ArrowDown" || e.key === "ArrowRight") j = (i + 1) % n;
        else if (e.key === "ArrowUp" || e.key === "ArrowLeft") j = (i - 1 + n) % n;
        else if (e.key === "Home") j = 0;
        else if (e.key === "End") j = n - 1;
        if (j !== null) { e.preventDefault(); select(tabs[j], true); }
      });
    });
  });

  // Hotspots: hover/focus shows the tooltip (CSS); click/tap pins it.
  var closeSpots = function (except) {
    document.querySelectorAll('.hotspot__btn[aria-expanded="true"]').forEach(function (b) {
      if (b !== except) b.setAttribute("aria-expanded", "false");
    });
  };
  document.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest(".hotspot__btn");
    if (btn) {
      var open = btn.getAttribute("aria-expanded") !== "true";
      closeSpots(btn);
      btn.setAttribute("aria-expanded", String(open));
    } else {
      closeSpots(null);
    }
  });
  document.addEventListener("keydown", function (e) { if (e.key === "Escape") closeSpots(null); });

  // Mosaic tiles: disclosure buttons (hover/focus also reveal via CSS).
  document.querySelectorAll(".tile").forEach(function (tile) {
    tile.addEventListener("click", function () {
      tile.setAttribute("aria-expanded", String(tile.getAttribute("aria-expanded") !== "true"));
    });
  });

  // Lightbox: enlarge a screen (largest capture, current theme).
  var dialog = document.getElementById("lightbox");
  if (dialog && typeof dialog.showModal === "function") {
    var pic = dialog.querySelector(".lightbox__pic");
    var title = document.getElementById("lightbox-title");
    var open = function (fig) {
      var themes = (fig.getAttribute("data-themes") || "light").split(",");
      var dark = root.getAttribute("data-theme") === "dark" || (!root.getAttribute("data-theme") && window.matchMedia("(prefers-color-scheme: dark)").matches);
      var theme = dark && themes.indexOf("dark") >= 0 ? "dark" : "light";
      var base = fig.getAttribute("data-base") + "-" + theme + "-" + fig.getAttribute("data-max");
      var sources = pic.querySelectorAll("source");
      var v = fig.getAttribute("data-v") ? "?v=" + fig.getAttribute("data-v") : "";
      sources[0].srcset = base + ".avif" + v;
      sources[1].srcset = base + ".webp" + v;
      var img = pic.querySelector("img");
      img.src = base + ".png" + v;
      var inner = fig.querySelector(".shot:not([hidden]) img, img");
      img.alt = inner ? inner.alt : "";
      var cap = fig.querySelector("figcaption");
      title.textContent = cap ? cap.textContent : "";
      dialog.showModal();
    };
    document.addEventListener("click", function (e) {
      var zoom = e.target.closest && e.target.closest("[data-zoom]");
      if (zoom) open(zoom.closest(".screen"));
    });
    dialog.addEventListener("click", function (e) { if (e.target === dialog) dialog.close(); });
  } else if (dialog) {
    document.querySelectorAll("[data-zoom]").forEach(function (b) { b.hidden = true; });
  }

  // Download page: highlight the visitor's platform.
  var cards = document.querySelectorAll("[data-os]");
  if (cards.length) {
    var ua = navigator.userAgent || "";
    var platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
    var os = /Win/i.test(platform) || /Windows/i.test(ua) ? "windows"
      : /Mac/i.test(platform) || /Mac OS X/i.test(ua) ? (/iPhone|iPad/i.test(ua) ? "" : "macos")
      : /Linux/i.test(platform) && !/Android/i.test(ua) ? "linux" : "";
    if (os) {
      cards.forEach(function (card) {
        if (card.getAttribute("data-os") === os) {
          card.classList.add("is-detected");
          card.parentNode.insertBefore(card, card.parentNode.firstElementChild);
        }
      });
      var hint = document.querySelector("[data-os-hint]");
      if (hint) hint.hidden = false;
    }
  }
})();
