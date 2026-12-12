// Contact form: client-side checks, JSON submit to /api/contact, and a mailto
// fallback when sending fails. Server messages are fixed strings; they are
// inserted with textContent only.
(function () {
  "use strict";
  var form = document.getElementById("contact-form");
  if (!form) return;
  var status = document.getElementById("form-status");
  var submit = form.querySelector("button[type=submit]");
  var widget = form.querySelector("[data-turnstile]");
  var FALLBACK = "karim@radex.ma";

  if (widget && widget.getAttribute("data-disabled") === "true") {
    show("error", "Le formulaire n’est pas encore configuré.", true);
    submit.disabled = true;
  }

  function show(kind, message, withFallback) {
    status.className = "form-status " + (kind === "ok" ? "is-ok" : "is-error");
    status.textContent = message;
    if (withFallback) {
      status.appendChild(document.createTextNode(" Écrivez-nous directement à "));
      var a = document.createElement("a");
      a.href = "mailto:" + FALLBACK;
      a.textContent = FALLBACK;
      status.appendChild(a);
      status.appendChild(document.createTextNode("."));
    }
    status.focus();
  }

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    form.querySelectorAll("[aria-invalid]").forEach(function (el) { el.removeAttribute("aria-invalid"); });
    if (!form.checkValidity()) {
      var firstBad = form.querySelector(":invalid");
      form.querySelectorAll(":invalid").forEach(function (el) { el.setAttribute("aria-invalid", "true"); });
      show("error", "Merci de compléter les champs obligatoires signalés.", false);
      if (firstBad) firstBad.focus();
      return;
    }
    var data = {};
    new FormData(form).forEach(function (v, k) { if (typeof v === "string") data[k] = v; });
    data.consent = form.elements.consent && form.elements.consent.checked;
    submit.disabled = true;
    submit.setAttribute("aria-busy", "true");
    fetch("/api/contact", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(data),
    })
      .then(function (res) { return res.json().catch(function () { return { ok: false }; }); })
      .then(function (body) {
        if (body && body.ok) {
          form.reset();
          show("ok", body.message || "Merci, votre message a bien été envoyé.", false);
        } else {
          if (body && body.fields) {
            body.fields.forEach(function (name) {
              var el = form.elements[name];
              if (el && el.setAttribute) el.setAttribute("aria-invalid", "true");
            });
          }
          show("error", (body && body.message) || "L’envoi a échoué.", true);
        }
      })
      .catch(function () { show("error", "Connexion impossible.", true); })
      .finally(function () {
        submit.disabled = false;
        submit.removeAttribute("aria-busy");
        if (window.turnstile && widget) { try { window.turnstile.reset(widget); } catch (e) {} }
      });
  });
})();
