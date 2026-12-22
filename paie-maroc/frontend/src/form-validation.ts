// In-app validation for forms marked `noValidate`: the browser's own bubbles
// are in the system language (often English) and float over the layout.
// The rules stay those of the markup (required, minLength, min/max, step,
// type, DateField's custom validity), so a form blocks exactly what it
// blocked before; only the messages change (fr/en/ar catalogs) and they are
// shown under each field through its `error` prop, keyed by `name`.
import { useLayoutEffect, useRef, useState } from "react";
import { t } from "./i18n";

type Control = HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;
export type FormErrors = Record<string, string>;

function isControl(element: Element): element is Control {
  return element instanceof HTMLInputElement || element instanceof HTMLSelectElement || element instanceof HTMLTextAreaElement;
}

/** French (or current language) message for one control, or "" when valid. */
export function controlError(control: Control): string {
  if (control.disabled || (control instanceof HTMLInputElement && control.type === "hidden")) return "";
  const validity = control.validity;
  const value = control.value;
  if (validity.customError) return control.validationMessage;
  if (validity.valueMissing || (control.required && !value.trim() && !(control instanceof HTMLInputElement && control.type === "checkbox"))) {
    if (control instanceof HTMLInputElement && control.type === "checkbox") return t("form.err.check");
    if (control instanceof HTMLSelectElement || control.getAttribute("role") === "combobox") return t("form.err.choose");
    return t("form.err.required");
  }
  if (!(control instanceof HTMLSelectElement)) {
    // Checked by hand: browsers flag tooShort only after a user edit.
    const minLength = control.minLength;
    if (minLength > 0 && value.length > 0 && value.trim().length < minLength) return t("form.err.minLength", { min: minLength });
  }
  if (validity.badInput || validity.typeMismatch || validity.patternMismatch) return t("form.err.format");
  if (validity.rangeUnderflow) return t("form.err.min", { min: (control as HTMLInputElement).min });
  if (validity.rangeOverflow) return t("form.err.max", { max: (control as HTMLInputElement).max });
  if (validity.stepMismatch) return t("form.err.step", { step: (control as HTMLInputElement).step });
  return "";
}

/**
 * Errors of every named control inside `root` (a form, or a sub-part of one
 * with its own button), and the first invalid control. Controls inside an
 * `exclude` match belong to another action and are skipped.
 */
export function collectFormErrors(root: HTMLElement, exclude?: string): { errors: FormErrors; first: Control | null } {
  const errors: FormErrors = {};
  let first: Control | null = null;
  for (const element of Array.from(root.querySelectorAll("input, select, textarea"))) {
    if (!isControl(element)) continue;
    if (exclude && element.closest(exclude)) continue;
    const message = controlError(element);
    if (!message) continue;
    if (element.name && !errors[element.name]) errors[element.name] = message;
    first ??= element;
  }
  return { errors, first };
}

/** Focuses a control; a hidden native select hands over to its visible trigger. */
export function focusControl(control: Element | null) {
  if (!(control instanceof HTMLElement)) return;
  const hidden = control instanceof HTMLSelectElement && control.closest(".field")?.querySelector<HTMLElement>("button");
  (hidden || control).focus();
}

function sameErrors(a: FormErrors, b: FormErrors) {
  const keys = Object.keys(a);
  return keys.length === Object.keys(b).length && keys.every((key) => a[key] === b[key]);
}

/**
 * Talents-style « tried » validation for a `noValidate` form:
 * `validate()` in the submit handler (false = stop, errors shown, first
 * invalid field focused); afterwards the errors follow the values live.
 */
export function useFormValidation<T extends HTMLElement = HTMLFormElement>({ exclude }: { exclude?: string } = {}) {
  const ref = useRef<T>(null);
  const [tried, setTried] = useState(false);
  const [errors, setErrors] = useState<FormErrors>({});
  useLayoutEffect(() => {
    if (!tried) return;
    if (!ref.current) {
      // Conditional form (dialog) closed: start clean when it opens again.
      setTried(false);
      setErrors({});
      return;
    }
    const next = collectFormErrors(ref.current, exclude).errors;
    setErrors((current) => (sameErrors(current, next) ? current : next));
  });
  function validate(): boolean {
    setTried(true);
    if (!ref.current) return true;
    const { errors: next, first } = collectFormErrors(ref.current, exclude);
    setErrors(next);
    focusControl(first);
    return !first;
  }
  function reset() {
    setTried(false);
    setErrors({});
  }
  return { ref, errors, validate, reset };
}
