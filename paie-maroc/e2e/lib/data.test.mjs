// Unit tests of the pure e2e helpers in data.mjs (no app, no relay):
//   node --test e2e/lib/data.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { reminderComparable } from "./data.mjs";

// Day of a poste at UTC instant `now` in a time zone `hours` from UTC.
const localDay = (now, hours) => new Date(now.getTime() + hours * 3600000).toISOString().slice(0, 10);
// What ListAnnualReminders shows (payroll.DueReminders): 30 days before to 60 days after.
const listed = (dueDate, day) => {
  const offset = (Date.parse(`${dueDate}T00:00:00Z`) - Date.parse(`${day}T00:00:00Z`)) / 86400000;
  return offset >= -60 && offset <= 30;
};

test("a reminder at the window edge is not compared when a UTC+14 poste is a day ahead", () => {
  // 2026-12-26 16:36 UTC: Casablanca on the 26th, Kiritimati on the 27th.
  const now = new Date("2026-12-26T16:36:00Z");
  assert.equal(localDay(now, 1), "2026-12-26");
  assert.equal(localDay(now, 14), "2026-12-27");
  // Listed by one poste and not the other: must stay out of the comparison.
  assert.ok(listed("2026-10-27", localDay(now, 1)) && !listed("2026-10-27", localDay(now, 14)));
  assert.equal(reminderComparable("2026-10-27", now), false);
  assert.equal(reminderComparable("2027-01-25", now), false);
  assert.equal(reminderComparable("2026-11-20", now), true);
});

test("every compared reminder is listed by every poste, whatever its time zone", () => {
  for (const iso of ["2026-12-26T00:30:00Z", "2026-12-26T10:30:00Z", "2026-12-26T23:59:00Z", "2027-03-01T05:00:00Z"]) {
    const now = new Date(iso);
    for (let d = -70; d <= 40; d++) {
      const due = new Date(now.getTime() + d * 86400000).toISOString().slice(0, 10);
      if (!reminderComparable(due, now)) continue;
      for (const hours of [-12, -5, 0, 1, 14]) {
        assert.ok(listed(due, localDay(now, hours)), `${due} at ${iso} UTC${hours >= 0 ? "+" : ""}${hours}`);
      }
    }
  }
});
