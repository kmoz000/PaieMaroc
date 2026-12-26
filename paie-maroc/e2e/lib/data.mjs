// Deterministic test data helpers.

/** 24-digit Moroccan RIB with a correct key (97 − (first22·100 mod 97)). */
export function ribWithKey(first22) {
  if (!/^\d{22}$/.test(first22)) throw new Error("22 chiffres attendus");
  const key = 97n - ((BigInt(first22) * 100n) % 97n);
  return first22 + String(key).padStart(2, "0");
}

/** Same RIB with a wrong key. */
export function ribWithBadKey(first22) {
  const good = ribWithKey(first22);
  const key = (Number(good.slice(22)) % 97) + 1;
  return first22 + String(key === Number(good.slice(22)) ? key + 1 : key).padStart(2, "0");
}

/** 9-digit CNSS number with the check digit verified by internal/cnss (weights 1,2,1,2…). */
export function cnssWithKey(first8) {
  const digits = String(first8).padStart(8, "0");
  let sum = 0;
  for (let i = 0; i < 8; i++) sum += Number(digits[i]) * (1 + (i % 2));
  return digits + String((10 - (sum % 10)) % 10);
}

/** Regex matching an amount as the UI prints it: "537.554,76" or "537 554,76" (any space kind). */
export function madPattern(centimes) {
  const abs = Math.abs(centimes);
  const groups = Math.floor(abs / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, "#");
  const units = groups.split("#").join("[.\\s\\u00a0\\u202f]?");
  return new RegExp(`(?<![\\d.])${centimes < 0 ? "[-−–]\\s?" : ""}${units},${String(abs % 100).padStart(2, "0")}`);
}

export const normalizeSpaces = (text) => text.replace(/[\s  ]+/g, " ").trim();

/** CNSS pre-established file (port of internal/cnss testPreEstablished). */
export function preEstablished({ affiliate, period, cnss, fullName }) {
  const fixed = (value, width) => value.padEnd(width, " ").slice(0, width);
  const yyyymm = period.replace("-", "");
  const a00 = "A00" + "00000000000001" + "A0" + " ".repeat(241);
  const a01 = "A01" + affiliate + yyyymm + fixed("ATLAS CONSEIL", 40) + fixed("SERVICES", 40) +
    fixed("1 RUE ATLAS", 120) + fixed("CASABLANCA", 20) + fixed("20000", 6) + "01" + `${yyyymm}01` + `${yyyymm.slice(0, 4)}1110`;
  const a02 = "A02" + affiliate + yyyymm + cnss + fixed(fullName, 60) + "02" + "030000" + "000000" + "030000" + " ".repeat(155);
  const a03 = "A03" + affiliate + yyyymm + "000001" + "000002" + "000000030000" + "000000000000" +
    "000000030000" + String(Number(cnss)).padStart(15, "0") + " ".repeat(181);
  return [a00, a01, a02, a03].join("\n") + "\n";
}

/** Pre-established file declaring every given insured employee (sorted by
 *  CNSS number, no family allowance), so that only unregistered employees
 *  become new hires. */
export function preEstablishedAll({ affiliate, period, insured }) {
  const fixed = (value, width) => value.padEnd(width, " ").slice(0, width);
  const yyyymm = period.replace("-", "");
  const rows = [...insured].sort((a, b) => a.cnss.localeCompare(b.cnss));
  const a00 = "A00" + "00000000000001" + "A0" + " ".repeat(241);
  const a01 = "A01" + affiliate + yyyymm + fixed("ATLAS CONSEIL", 40) + fixed("SERVICES", 40) +
    fixed("1 RUE ATLAS", 120) + fixed("CASABLANCA", 20) + fixed("20000", 6) + "01" + `${yyyymm}01` + `${yyyymm.slice(0, 4)}1110`;
  const a02 = rows.map((r) => "A02" + affiliate + yyyymm + r.cnss + fixed(r.fullName, 60) + "00" + "000000" + "000000" + "000000" + " ".repeat(155));
  const total = rows.reduce((sum, r) => sum + Number(r.cnss), 0);
  const a03 = "A03" + affiliate + yyyymm + String(rows.length).padStart(6, "0") + "000000" + "000000000000" + "000000000000" +
    "000000000000" + String(total).padStart(15, "0") + " ".repeat(181);
  return [a00, a01, ...a02, a03].join("\n") + "\n";
}

/** Reads every page of a cursor-paginated binding. */
export async function allPages(view, method, ...leading) {
  const items = [];
  let cursor = "";
  for (let guard = 0; guard < 200; guard++) {
    const page = await view.call(method, ...leading, cursor, "", 500);
    items.push(...(page.items || []));
    if (!page.nextCursor) break;
    cursor = page.nextCursor;
  }
  return items;
}

/**
 * Annual reminders are listed from the poste's local day (30 days before the
 * due date to 60 days after), so two postes in different time zones (spec 33: one
 * clone in UTC+14) legitimately list different reminders at a window edge
 * for part of the day. Only reminders whose due date is at least 2 days
 * inside the window on the UTC day `now` are compared: those are listed by
 * every poste whatever its time zone (local day within one day of UTC).
 */
export function reminderComparable(dueDate, now = new Date()) {
  const day = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  const due = Date.parse(`${dueDate}T00:00:00Z`);
  if (Number.isNaN(due)) return true;
  const offset = Math.round((due - day) / 86400000); // due date minus today
  return offset >= -58 && offset <= 28;
}
