import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
  return {
    GetDataNotices: vi.fn(),
    ResolveSyncConflict: vi.fn(),
    ListAnnualReminders: vi.fn(),
    MarkAnnualReminderDone: vi.fn(),
    SnoozeAnnualReminder: vi.fn(),
  };
});

vi.mock("../../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { NotificationBell } = await import("./data-notices");
const { EmployeesDirectory } = await import("../period-roster");

const reminders = {
  today: "2026-12-18",
  items: [
    { employeeId: "EMP-1", firstName: "Salma", lastName: "Tazi", siteId: "SITE-01", kind: "salary_review", year: 2026, dueDate: "2026-12-30", daysLeft: 12 },
    {
      employeeId: "EMP-1", firstName: "Salma", lastName: "Tazi", siteId: "SITE-01", kind: "seniority_step", year: 2026, dueDate: "2026-12-30",
      daysLeft: 12, years: 5, rateBp: 1000, prevRateBp: 500,
    },
    { employeeId: "EMP-2", firstName: "Omar", lastName: "Alami", siteId: "SITE-01", kind: "medical_visit", year: 2026, dueDate: "2026-12-01", daysLeft: -17 },
  ],
};

beforeEach(() => {
  for (const mock of Object.values(mocks)) mock.mockReset();
  mocks.GetDataNotices.mockResolvedValue({ blocking: 0, todo: 0, sites: [], general: [], employees: [], nextCursor: "", employeeMatches: 0 });
  mocks.ListAnnualReminders.mockResolvedValue(reminders);
  mocks.MarkAnnualReminderDone.mockResolvedValue(undefined);
  mocks.SnoozeAnnualReminder.mockResolvedValue(undefined);
});

describe("Rappels annuels in the bell", () => {
  it("counts and groups the reminders, with the new seniority rate", async () => {
    render(<NotificationBell activeSiteId="SITE-01" onComplete={() => undefined} />);
    const bell = await screen.findByRole("button", { name: /3 élément\(s\) à traiter, dont 0 bloquant/ });
    expect(mocks.ListAnnualReminders).toHaveBeenCalledWith("SITE-01");
    await userEvent.click(bell);
    const group = screen.getByTestId("annual-reminders");
    expect(within(group).getByText("Rappels annuels")).toBeInTheDocument();
    expect(within(group).getByText(/Révision salariale · Échéance 30\/12\/2026 \(dans 12 jours\)/)).toBeInTheDocument();
    expect(within(group).getByText("5 ans : prime 5 % → 10 %")).toBeInTheDocument();
    expect(within(group).getByText(/Visite médicale · Échéance 01\/12\/2026 \(en retard de 17 jours\)/)).toBeInTheDocument();
  });

  it("« Fait » and « Reporter » call their method for that occurrence and refresh", async () => {
    render(<NotificationBell activeSiteId="ALL" onComplete={() => undefined} />);
    await userEvent.click(await screen.findByRole("button", { name: /3 élément\(s\)/ }));
    const group = screen.getByTestId("annual-reminders");
    await waitFor(() => expect(mocks.ListAnnualReminders).toHaveBeenCalledTimes(2)); // mount + open
    await userEvent.click(within(group).getAllByRole("button", { name: "Fait" })[2]);
    expect(mocks.MarkAnnualReminderDone).toHaveBeenCalledWith("EMP-2", "medical_visit", 2026, "2026-12-01");
    await waitFor(() => expect(mocks.ListAnnualReminders).toHaveBeenCalledTimes(3)); // refreshed after « Fait »
    await userEvent.click(within(screen.getByTestId("annual-reminders")).getAllByRole("button", { name: "Reporter" })[0]);
    expect(mocks.SnoozeAnnualReminder).toHaveBeenCalledWith("EMP-1", "salary_review", 2026, "2026-12-30");
    expect(mocks.MarkAnnualReminderDone).toHaveBeenCalledTimes(1);
  });

  it("shows an error from the backend and keeps the reminder", async () => {
    mocks.MarkAnnualReminderDone.mockRejectedValue(new Error("refusé"));
    render(<NotificationBell activeSiteId="ALL" onComplete={() => undefined} />);
    await userEvent.click(await screen.findByRole("button", { name: /3 élément\(s\)/ }));
    await userEvent.click(within(screen.getByTestId("annual-reminders")).getAllByRole("button", { name: "Fait" })[0]);
    expect(await screen.findByText("refusé")).toBeInTheDocument();
  });
});

describe("Rappels annuels filter on Collaborateurs", () => {
  const employee = (id: string, firstName: string) =>
    ({ id, firstName, lastName: "X", cin: "", cnss: "", rib: "", daysWorked: 0, dependants: 0, grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0, hireDate: "2020-12-30" }) as never;

  it("keeps only the collaborateurs with a reminder and shows their status", async () => {
    render(
      <EmployeesDirectory
        employees={[employee("EMP-1", "Salma"), employee("EMP-2", "Omar"), employee("EMP-3", "Nadia")]}
        loading={false}
        rosterIds={new Set()}
        period=""
        sites={[]}
        canEdit
        onCreate={() => undefined}
        onImport={() => undefined}
        onEdit={() => undefined}
      />,
    );
    const filter = await screen.findByRole("button", { name: "Rappels annuels (2)" });
    expect(screen.getByText(/Nadia/)).toBeInTheDocument();
    await userEvent.click(filter);
    expect(filter).toHaveAttribute("aria-pressed", "true");
    await waitFor(() => expect(screen.queryByText(/Nadia/)).not.toBeInTheDocument());
    const statuses = screen.getAllByTestId("reminder-status").map((node) => node.textContent);
    expect(statuses.some((text) => text?.includes("Révision salariale") && text.includes("Palier d'ancienneté"))).toBe(true);
  });
});
