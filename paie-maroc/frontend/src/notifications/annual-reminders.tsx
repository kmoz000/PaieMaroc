import { useEffect, useRef, useState } from "react";
import { ListAnnualReminders, MarkAnnualReminderDone, SnoozeAnnualReminder } from "../../wailsjs/go/main/App";
import { t, type MessageKey } from "../i18n";
import "./annual-reminders.css";

// « Rappels annuels »: yearly reminders per collaborateur computed by the
// backend (payroll.DueReminders) — salary review, seniority step, annual
// interview, medical visit — shown 30 days before the due date. « Fait »
// records the occurrence as done (and, for the medical visit, the last visit
// date); « Reporter » hides it for 30 days. Both are synced to the group.

export type ReminderKind = "salary_review" | "seniority_step" | "annual_review" | "medical_visit";
export type AnnualReminder = {
  employeeId: string;
  firstName: string;
  lastName: string;
  siteId: string;
  kind: ReminderKind;
  year: number;
  dueDate: string;
  daysLeft: number;
  years?: number;
  rateBp?: number;
  prevRateBp?: number;
};
export type AnnualReminderList = { today: string; items: AnnualReminder[] };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
export const emptyReminders: AnnualReminderList = { today: "", items: [] };
/** The bell lists at most this many; the rest is on Collaborateurs. */
export const BELL_REMINDER_LIMIT = 30;

/** Never throws: no reminders when the backend is missing or refuses. */
export async function loadReminders(siteId: string): Promise<AnnualReminderList> {
  if (!isNative()) return emptyReminders;
  try {
    const result = (await ListAnnualReminders(siteId === "ALL" ? "" : siteId)) as unknown as AnnualReminderList;
    return { today: result?.today || "", items: result?.items || [] };
  } catch {
    return emptyReminders;
  }
}

export function markReminderDone(reminder: AnnualReminder): Promise<void> {
  return MarkAnnualReminderDone(reminder.employeeId, reminder.kind, reminder.year, reminder.dueDate);
}

export function snoozeReminder(reminder: AnnualReminder): Promise<void> {
  return SnoozeAnnualReminder(reminder.employeeId, reminder.kind, reminder.year, reminder.dueDate);
}

function displayDate(value: string) {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  return match ? `${match[3]}/${match[2]}/${match[1]}` : value;
}

const percent = (bp = 0) => String(bp / 100);

/** Short status text: kind, due date and how far (no icons). */
export function reminderStatus(reminder: AnnualReminder): string {
  const when =
    reminder.daysLeft === 0
      ? t("reminder.dueToday")
      : reminder.daysLeft > 0
        ? t("reminder.dueIn", { count: reminder.daysLeft })
        : t("reminder.overdue", { count: -reminder.daysLeft });
  return `${t(`reminder.kind.${reminder.kind}` as MessageKey)} · ${t("reminder.dueOn", { date: displayDate(reminder.dueDate) })} (${when})`;
}

/** Detail line of a seniority step: the new rate. */
export function reminderDetail(reminder: AnnualReminder): string {
  if (reminder.kind !== "seniority_step") return "";
  return t("reminder.seniority", { years: reminder.years ?? 0, prev: percent(reminder.prevRateBp), rate: percent(reminder.rateBp) });
}

const reminderKey = (reminder: AnnualReminder) => `${reminder.employeeId}:${reminder.kind}:${reminder.year}`;

/** Bell group « Rappels annuels » with « Fait » / « Reporter » per reminder. */
export function ReminderSection({ reminders, onChanged }: { reminders: AnnualReminder[]; onChanged: () => void }) {
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  if (reminders.length === 0) return null;
  const shown = reminders.slice(0, BELL_REMINDER_LIMIT);
  async function act(reminder: AnnualReminder, action: (reminder: AnnualReminder) => Promise<void>) {
    if (busy) return;
    setBusy(reminderKey(reminder));
    setError("");
    try {
      await action(reminder);
      onChanged();
    } catch (reason) {
      setError(String((reason as Error)?.message || reason));
    } finally {
      setBusy("");
    }
  }
  return (
    <section className="notice-section reminders" data-testid="annual-reminders">
      <h4>{t("reminder.group")}</h4>
      {error && <p className="rx-alert">{error}</p>}
      <ul>
        {shown.map((reminder) => {
          const key = reminderKey(reminder);
          const detail = reminderDetail(reminder);
          return (
            <li key={key} className={`notice-item reminder-item${reminder.daysLeft < 0 ? " overdue" : ""}`}>
              <div className="notice-item-head">
                <strong>
                  {reminder.firstName} {reminder.lastName} (<bdi>{reminder.employeeId}</bdi>)
                </strong>
                <span className="reminder-actions">
                  <button type="button" className="button secondary small" disabled={Boolean(busy)} onClick={() => void act(reminder, markReminderDone)}>
                    {t("reminder.done")}
                  </button>
                  <button
                    type="button"
                    className="button secondary small"
                    title={t("reminder.snoozeTitle")}
                    disabled={Boolean(busy)}
                    onClick={() => void act(reminder, snoozeReminder)}
                  >
                    {t("reminder.snooze")}
                  </button>
                </span>
              </div>
              <ul className="notice-fields">
                <li>{reminderStatus(reminder)}</li>
                {detail && <li>{detail}</li>}
              </ul>
            </li>
          );
        })}
      </ul>
      {reminders.length > shown.length && <p className="notice-more">{t("reminder.more", { count: reminders.length - shown.length })}</p>}
    </section>
  );
}

/** Minimum delay between two « data changed » reloads of the Collaborateurs list. */
const RELOAD_INTERVAL = 15_000;

/**
 * Reminders for the Collaborateurs filter: loaded when enabled, then on
 * « data changed » at most every RELOAD_INTERVAL (one request in flight,
 * dropped on leave).
 */
export function useAnnualReminders(enabled: boolean, siteId: string, changedEvent: string): AnnualReminderList {
  const [data, setData] = useState<AnnualReminderList>(emptyReminders);
  const inFlight = useRef(false);
  const last = useRef(0);
  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    const load = (force = false) => {
      if (inFlight.current || (!force && Date.now() - last.current < RELOAD_INTERVAL)) return;
      inFlight.current = true;
      last.current = Date.now();
      loadReminders(siteId)
        .then((next) => alive && setData(next))
        .finally(() => {
          inFlight.current = false;
        });
    };
    const onChanged = () => load();
    load(true);
    window.addEventListener(changedEvent, onChanged);
    return () => {
      alive = false;
      window.removeEventListener(changedEvent, onChanged);
    };
  }, [enabled, siteId, changedEvent]);
  return data;
}
