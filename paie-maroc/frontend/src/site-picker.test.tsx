import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { SitePicker, withLetterheadLogos } from "./site-picker";

// jsdom has no layout: the open list scrolls its active option into view.
Element.prototype.scrollIntoView = function () {};

const sites = [
  { id: "SITE-01", name: "Siège principal", logo: "UElDS0VS" },
  { id: "SITE-02", name: "Agadir" },
  { id: "SITE-03", name: "Marrakech" },
];

describe("withLetterheadLogos", () => {
  it("fills only sites without a picker logo", () => {
    const merged = withLetterheadLogos(sites, { "SITE-01": "TEVUVEVS", "SITE-02": "QUdBRElS" });
    expect(merged.map((s) => s.logo)).toEqual(["UElDS0VS", "QUdBRElS", undefined]);
    expect(merged[0]).toBe(sites[0]);
    expect(merged[2]).toBe(sites[2]);
  });
});

describe("SitePicker with a letterhead logo", () => {
  it("shows the logo in the trigger and in the list", async () => {
    const merged = withLetterheadLogos(sites, { "SITE-02": "QUdBRElS" });
    const { container } = render(<SitePicker sites={merged} value="SITE-02" onChange={() => {}} />);
    const trigger = container.querySelector(".site-picker-trigger, button") as HTMLElement;
    expect(trigger.querySelector("img")?.getAttribute("src")).toBe("data:image/png;base64,QUdBRElS");
    await userEvent.click(trigger);
    const option = screen.getByRole("option", { name: /Agadir/ });
    expect(option.querySelector("img")?.getAttribute("src")).toBe("data:image/png;base64,QUdBRElS");
    const marrakech = screen.getByRole("option", { name: /Marrakech/ });
    expect(marrakech.querySelector("img")).toBeNull();
  });
});
