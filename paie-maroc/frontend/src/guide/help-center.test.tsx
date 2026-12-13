import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ARTICLES, HelpCenter, searchArticles } from "./help-center";
import { Markdown, parseArticle } from "./markdown";
import { GUIDE_PAGES } from "./tours";

describe("help center", () => {
  it("bundles an article for every page, each linked to an existing tour", () => {
    const tours = new Set(ARTICLES.map((article) => article.tour));
    for (const page of GUIDE_PAGES) expect(tours.has(page), page).toBe(true);
    for (const article of ARTICLES) expect(GUIDE_PAGES).toContain(article.tour);
  });

  it("searches titles, keywords and text without accents or case", () => {
    expect(searchArticles(ARTICLES, "simt").map((a) => a.id)).toContain("06-exports");
    expect(searchArticles(ARTICLES, "HEURES supplementaires").map((a) => a.id)).toContain("03-paie");
    expect(searchArticles(ARTICLES, "zzz introuvable")).toEqual([]);
    expect(searchArticles(ARTICLES, "")).toHaveLength(ARTICLES.length);
  });

  it("filters the list as the user types and opens the matching article", async () => {
    const user = userEvent.setup();
    render(<HelpCenter />);
    await user.type(screen.getByLabelText("Rechercher dans l’aide"), "navette");
    const list = screen.getByRole("list", { name: "Fiches d’aide" });
    expect(within(list).getAllByRole("button").length).toBeGreaterThan(0);
    expect(screen.getByRole("article", { name: "Pointage et navette" })).toHaveTextContent("REPO repos");
    expect(screen.getByRole("button", { name: /Visite guidée : Journal de pointage/ })).toBeInTheDocument();
    await user.clear(screen.getByLabelText("Rechercher dans l’aide"));
    await user.type(screen.getByLabelText("Rechercher dans l’aide"), "zzz");
    expect(screen.getByText(/Aucune fiche ne correspond/)).toBeInTheDocument();
  });

  it("toggles first-visit tours", async () => {
    const user = userEvent.setup();
    render(<HelpCenter />);
    const box = screen.getByRole("checkbox", { name: /Visite guidée à la première ouverture/ });
    expect(box).not.toBeChecked(); // test-setup turns them off
    await user.click(box);
    expect(localStorage.getItem("radex.guide.autoTours")).toBeNull();
    await user.click(box);
    expect(localStorage.getItem("radex.guide.autoTours")).toBe("off");
  });

  it("renders markdown as text, never as HTML", () => {
    const article = parseArticle("x", "---\ntitle: T\ntour: sites\n---\n# Titre\n\nTexte **gras** et `code` <img src=x onerror=alert(1)>\n\n- un\n- deux\n\n1. a\n2. b\n");
    expect(article).toMatchObject({ title: "T", tour: "sites" });
    const alert = vi.spyOn(window, "alert").mockImplementation(() => {});
    const { container } = render(<Markdown source={article.body} />);
    expect(container.querySelector("img")).toBeNull();
    expect(container).toHaveTextContent("<img src=x onerror=alert(1)>");
    expect(container.querySelector("strong")).toHaveTextContent("gras");
    expect(container.querySelector("code")).toHaveTextContent("code");
    expect(container.querySelectorAll("ul li")).toHaveLength(2);
    expect(container.querySelectorAll("ol li")).toHaveLength(2);
    expect(alert).not.toHaveBeenCalled();
  });
});
