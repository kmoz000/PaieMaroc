import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";

const api = vi.hoisted(() => ({
  SuggestValues: vi.fn(async (_kind: string, query: string) =>
    ["Comptable", "Chef comptable", "Chauffeur"].filter((value) => value.toLowerCase().includes(query.toLowerCase())),
  ),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { Combobox, SearchSelect, employeeOptions, filterChoices, resetSuggestionCache } from "./combobox";

function FreeText({ onSubmit }: { onSubmit: () => void }) {
  const [value, setValue] = useState("");
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
    >
      <Combobox kind="jobTitle" name="jobTitle" label="Poste" value={value} set={setValue} />
      <output data-testid="value">{value}</output>
    </form>
  );
}

beforeEach(() => {
  (window as unknown as { go?: unknown }).go = {};
  resetSuggestionCache();
  api.SuggestValues.mockClear();
});
afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

describe("Combobox", () => {
  it("suggests database values, navigates with arrows and picks with Enter without submitting", async () => {
    const submit = vi.fn();
    render(<FreeText onSubmit={submit} />);
    const input = screen.getByRole("combobox", { name: /Poste/ });
    await userEvent.type(input, "comp");
    const options = await screen.findAllByRole("option");
    expect(options.map((option) => option.textContent)).toEqual(["Comptable", "Chef comptable"]);
    expect(api.SuggestValues).toHaveBeenLastCalledWith("jobTitle", "comp", 8);
    await userEvent.keyboard("{ArrowDown}{ArrowDown}");
    expect(input.getAttribute("aria-activedescendant")).toMatch(/-1$/);
    await userEvent.keyboard("{Enter}");
    expect(screen.getByTestId("value").textContent).toBe("Chef comptable");
    expect(submit).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  it("closes the list on Escape and marks the key as handled (dialogs stay open)", async () => {
    render(<FreeText onSubmit={() => undefined} />);
    const input = screen.getByRole("combobox", { name: /Poste/ });
    await userEvent.type(input, "c");
    await screen.findAllByRole("option");
    const escape = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    fireEvent(input, escape);
    expect(escape.defaultPrevented).toBe(true);
    await waitFor(() => expect(screen.queryByRole("listbox")).toBeNull());
  });

  it("stays a plain input outside the desktop app", async () => {
    delete (window as unknown as { go?: unknown }).go;
    render(<FreeText onSubmit={() => undefined} />);
    await userEvent.type(screen.getByRole("combobox", { name: /Poste/ }), "comp");
    await new Promise((resolve) => setTimeout(resolve, 250));
    expect(api.SuggestValues).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();
  });
});

describe("SearchSelect", () => {
  function Picker({ onPick }: { onPick: (value: string) => void }) {
    const [value, setValue] = useState("");
    const employees = [
      { id: "EMP-0001", firstName: "Amine", lastName: "Alaoui" },
      { id: "EMP-0002", firstName: "Zineb", lastName: "Bennani" },
      { id: "EMP-0003", firstName: "Hélène", lastName: "Idrissi" },
    ];
    return (
      <SearchSelect
        label="Salarié"
        value={value}
        set={(next) => {
          setValue(next);
          onPick(next);
        }}
        options={employeeOptions(employees, "Tous les salariés")}
      />
    );
  }

  it("filters by name or matricule (accents ignored) and selects with Enter", async () => {
    const pick = vi.fn();
    render(<Picker onPick={pick} />);
    const input = screen.getByRole("combobox", { name: /Salarié/ });
    expect(input).toHaveProperty("placeholder", "Tous les salariés");
    await userEvent.click(input);
    await userEvent.type(input, "helene");
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["Hélène IdrissiEMP-0003"]);
    await userEvent.keyboard("{Enter}");
    expect(pick).toHaveBeenCalledWith("EMP-0003");
    expect((input as HTMLInputElement).value).toBe("Hélène Idrissi");
    await userEvent.clear(input);
    await userEvent.type(input, "0002");
    await userEvent.keyboard("{Enter}");
    expect(pick).toHaveBeenLastCalledWith("EMP-0002");
  });

  it("stays closed on plain focus and opens on click, typing or ArrowDown", async () => {
    render(<Picker onPick={vi.fn()} />);
    const input = screen.getByRole("combobox", { name: /Salarié/ });
    await userEvent.tab();
    expect(input).toHaveFocus();
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.queryAllByRole("option").length).toBeGreaterThan(0);
    await userEvent.keyboard("{Escape}");
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    await userEvent.click(input);
    expect(screen.queryAllByRole("option").length).toBeGreaterThan(0);
    await userEvent.keyboard("{Enter}");
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    await userEvent.type(input, "h");
    expect(screen.queryAllByRole("option").length).toBeGreaterThan(0);
  });
});

describe("filterChoices", () => {
  it("puts prefix matches before inner matches", () => {
    expect(filterChoices(["Chef comptable", "Comptable", "Chauffeur"], "COMP", (v) => v)).toEqual(["Comptable", "Chef comptable"]);
  });
});
