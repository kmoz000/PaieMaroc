import { screen } from "@testing-library/react";
import { render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import App from "../App";

// Browser preview (demo roster): the palette opens the exact fiche, from any page.
describe("command palette in the app", () => {
  it("opens an employee's fiche from Ctrl+K, whatever the current page", async () => {
    window.localStorage.clear();
    const user = userEvent.setup();
    render(<App />);
    await screen.findByRole("button", { name: /Recherche globale/ }, { timeout: 3000 });
    await user.keyboard("{Control>}k{/Control}");
    const input = await screen.findByRole("combobox", { name: /Rechercher un collaborateur/ }, { timeout: 3000 });
    await user.type(input, "benjelon"); // one letter missing
    await screen.findByRole("option", { name: /Ouvrir la fiche de Lina Benjelloun/ }, { timeout: 3000 });
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("heading", { level: 1, name: "Lina Benjelloun" }, { timeout: 3000 })).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Recherche globale" })).toBeNull();
  });
});
