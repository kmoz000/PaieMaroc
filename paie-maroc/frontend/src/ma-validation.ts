// Moroccan identifiers and payroll inputs: normalisation and validation.
// TypeScript mirror of internal/mavalid (Go) — same rules, same messages, same
// test vectors (internal/mavalid/testdata/vectors.json). Reference:
// .claude/skills/moroccan-data-formats/SKILL.md.
//
// Every validator returns { value, error }: `value` is the normalised input
// (put it back in the field on blur), `error` a French message or "" when
// valid. An empty input is valid: callers decide which fields are mandatory.

export type Checked = { value: string; error: string };

export const maLimits = {
  ice: 15,
  if: 10,
  taxePro: 10,
  rc: 40,
  cnssAffiliate: 7,
  cnssNumber: 9,
  rib: 24,
  postalCode: 5,
  email: 254,
  cimr: 20,
  mutuelle: 30,
  name: 80,
  address: 200,
  /** Code du travail, art. 143. */
  minWorkingAge: 15,
} as const;

/** maxLength for inputs that accept spaced paste ("007 780 …"). */
export const maInputMax = {
  ice: 19,
  if: 12,
  taxePro: 12,
  cnssAffiliate: 9,
  cnssNumber: 11,
  rib: 30,
  phone: 20,
} as const;

export const maMessages = {
  iceLength: "L'ICE comporte exactement 15 chiffres.",
  iceKey: "La clé de l'ICE (2 derniers chiffres) est incorrecte : vérifiez le numéro sur l'attestation ICE.",
  if: "L'identifiant fiscal (IF) ne contient que des chiffres (10 au maximum).",
  rc: "Le n° de RC contient des chiffres, éventuellement avec le tribunal (lettres, chiffres, espaces, . / -, 40 caractères maximum).",
  taxePro: "Le n° de taxe professionnelle (patente) ne contient que des chiffres (10 au maximum).",
  cnssAffiliate: "Le n° d'affiliation CNSS comporte exactement 7 chiffres.",
  cnssLength: "Le numéro CNSS doit contenir exactement 9 chiffres, ou rester vide pour un nouvel entrant.",
  cnssKey: "La clé du numéro CNSS est invalide (dernier chiffre) : vérifiez le numéro sur la carte d'immatriculation.",
  cin: "Le CIN doit contenir 1 à 2 lettres puis 3 à 8 chiffres.",
  ribLength: "Le RIB marocain doit contenir exactement 24 chiffres.",
  ribKey: "La clé du RIB (2 derniers chiffres) est incorrecte : le virement serait rejeté par la banque.",
  phone: "Téléphone invalide : 10 chiffres commençant par 05, 06, 07 ou 08 (ou +212…, ou +indicatif étranger).",
  email: "Adresse e-mail invalide.",
  postalCode: "Le code postal comporte 5 chiffres.",
  cimr: "Le n° CIMR ne contient que des lettres et des chiffres (20 au maximum).",
  mutuelle: "Le n° de mutuelle ne contient que des lettres, chiffres, tirets ou barres (30 au maximum).",
  controlChars: "Caractères de contrôle interdits.",
  passport: "Le n° de passeport contient 5 à 20 lettres ou chiffres, dont au moins un chiffre.",
  residenceCard: "Le n° de carte de séjour contient 4 à 20 lettres ou chiffres, dont au moins un chiffre.",
} as const;

const ok = (value: string): Checked => ({ value, error: "" });
const fail = (value: string, error: string): Checked => ({ value, error });

/** Removes whitespace (incl. non-breaking spaces), dashes and dots. */
export function compact(value: string): string {
  return value.replace(/[\s  .-]/g, "");
}

/** value mod 97 for a string of digits (chunked, no BigInt needed). */
function mod97(digits: string): number {
  let rest = 0;
  for (let index = 0; index < digits.length; index += 7)
    rest = Number(`${rest}${digits.slice(index, index + 7)}`) % 97;
  return rest;
}

function digitsOf(value: string, length: number, message: string): Checked {
  const c = compact(value);
  if (c === "") return ok("");
  if (!/^[0-9]+$/.test(c) || c.length !== length) return fail(c, message);
  return ok(c);
}

function digitsUpTo(value: string, max: number, message: string): Checked {
  const c = compact(value);
  if (c === "") return ok("");
  if (!/^[0-9]+$/.test(c) || c.length > max) return fail(c, message);
  return ok(c);
}

/** ICE: 15 digits (9 entreprise + 4 établissement + 2 clé), divisible by 97. */
export function checkICE(value: string): Checked {
  const r = digitsOf(value, maLimits.ice, maMessages.iceLength);
  if (r.error || r.value === "") return r;
  return mod97(r.value) === 0 ? r : fail(r.value, maMessages.iceKey);
}

export const checkIF = (value: string) => digitsUpTo(value, maLimits.if, maMessages.if);
export const checkTaxePro = (value: string) => digitsUpTo(value, maLimits.taxePro, maMessages.taxePro);

/** RC: number, optionally with the tribunal ("512347 Casablanca", "RC 4521"). */
export function checkRC(value: string): Checked {
  const normalized = value.trim().split(/\s+/).filter(Boolean).join(" ");
  if (normalized === "") return ok("");
  if ([...normalized].length > maLimits.rc || !/^[\p{L}0-9 '’./:°-]+$/u.test(normalized) || !/[0-9]/.test(normalized))
    return fail(normalized, maMessages.rc);
  return ok(normalized);
}

/** CNSS key: weights 1, 2, 1, 2… on the preceding digits, key = (10 − sum mod 10) mod 10. */
export function cnssCheckDigit(value: string): boolean {
  if (value.length < 2 || !/^[0-9]+$/.test(value)) return false;
  let sum = 0;
  for (let index = 0; index < value.length - 1; index++) sum += Number(value[index]) * (1 + (index % 2));
  return (10 - (sum % 10)) % 10 === Number(value[value.length - 1]);
}

/** Employer affiliation number: 7 digits (key not enforced, unconfirmed). */
export const checkCNSSAffiliate = (value: string) => digitsOf(value, maLimits.cnssAffiliate, maMessages.cnssAffiliate);

/** Employee immatriculation: 9 digits with key; 999999999 accepted. */
export function checkCNSSNumber(value: string): Checked {
  const r = digitsOf(value, maLimits.cnssNumber, maMessages.cnssLength);
  if (r.error || r.value === "") return r;
  return r.value === "999999999" || cnssCheckDigit(r.value) ? r : fail(r.value, maMessages.cnssKey);
}

/** CIN (CNIE): 1–2 letters then 3–8 digits, upper-cased. */
export function checkCIN(value: string): Checked {
  const c = compact(value).toUpperCase();
  if (c === "") return ok("");
  return /^[A-Z]{1,2}[0-9]{3,8}$/.test(c) ? ok(c) : fail(c, maMessages.cin);
}

/** RIB key from the first 22 digits: 97 − (n × 100 mod 97). */
export function ribKey(first22: string): string {
  return String(97 - mod97(`${first22}00`)).padStart(2, "0");
}

/** RIB: 24 digits (banque 3 + ville 3 + compte 16 + clé 2) with a valid key. */
export function checkRIB(value: string): Checked {
  const r = digitsOf(value, maLimits.rib, maMessages.ribLength);
  if (r.error || r.value === "") return r;
  // Compare the key itself (01–97): "mod 97 = 0" would also accept 00 for 97.
  return ribKey(r.value.slice(0, 22)) === r.value.slice(22) ? r : fail(r.value, maMessages.ribKey);
}

/** Phone: Moroccan numbers normalised to 0XXXXXXXXX; foreign ones to +CC…. */
export function checkPhone(value: string): Checked {
  let c = value.replace(/[\s  .()/-]/g, "");
  if (c === "") return ok("");
  if (c.startsWith("00")) c = `+${c.slice(2)}`;
  if (c.startsWith("+212")) c = `0${c.slice(4).replace(/^0/, "")}`;
  if (/^0[5-8][0-9]{8}$/.test(c) || (/^\+[1-9][0-9]{7,14}$/.test(c) && !c.startsWith("+212"))) return ok(c);
  return fail(c, maMessages.phone);
}

/** E-mail: a single bare address with a dotted domain, 254 characters at most. */
export function checkEmail(value: string): Checked {
  const t = value.trim();
  if (t === "") return ok("");
  const valid =
    t.length <= maLimits.email &&
    /^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+(\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+)*@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$/.test(t);
  return valid ? ok(t) : fail(t, maMessages.email);
}

export const checkPostalCode = (value: string) => digitsOf(value, maLimits.postalCode, maMessages.postalCode);

/** CIMR matricule: letters and digits, 20 at most (format not published). */
export function checkCIMR(value: string): Checked {
  const c = compact(value).toUpperCase();
  if (c === "") return ok("");
  return /^[A-Z0-9]{1,20}$/.test(c) ? ok(c) : fail(c, maMessages.cimr);
}

/** Mutuelle adherent number: letters, digits, - and /, 30 at most. */
export function checkMutuelle(value: string): Checked {
  const c = value.replace(/\s+/g, "").toUpperCase();
  if (c === "") return ok("");
  return /^[A-Z0-9][A-Z0-9/-]{0,29}$/.test(c) ? ok(c) : fail(c, maMessages.mutuelle);
}

/** Foreign passport number: 5–20 letters and digits with at least one digit (à confirmer). */
export function checkPassport(value: string): Checked {
  const c = compact(value).toUpperCase();
  if (c === "") return ok("");
  return /^[A-Z0-9]{5,20}$/.test(c) && /[0-9]/.test(c) ? ok(c) : fail(c, maMessages.passport);
}

/** Carte de séjour (DGSN) number: 4–20 letters and digits with at least one digit (à confirmer). */
export function checkResidenceCard(value: string): Checked {
  const c = compact(value).toUpperCase();
  if (c === "") return ok("");
  return /^[A-Z0-9]{4,20}$/.test(c) && /[0-9]/.test(c) ? ok(c) : fail(c, maMessages.residenceCard);
}

/** Trimmed free text: no control characters, `max` characters at most. */
export function checkText(value: string, max: number): Checked {
  const t = value.trim();
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f-\u009f]/.test(t)) return fail(t, maMessages.controlChars);
  if ([...t].length > max) return fail(t, `${max} caractères maximum.`);
  return ok(t);
}
