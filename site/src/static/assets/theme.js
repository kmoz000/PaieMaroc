// Applies the saved theme before first paint (loaded synchronously in <head>).
// The preference lives in localStorage only: no cookie.
(function () {
  document.documentElement.classList.add("js");
  try {
    var t = localStorage.getItem("radex-theme");
    if (t === "light" || t === "dark") document.documentElement.setAttribute("data-theme", t);
  } catch (e) {}
})();
