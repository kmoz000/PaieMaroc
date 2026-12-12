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
