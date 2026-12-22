import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Select } from "./ds-select";

describe("Select (design-system picker)", () => {
  it("describes the visible trigger with the field error, like a native control", () => {
    render(
      <>
        <Select aria-label="Pièce d’identité" value="" onChange={() => {}} aria-invalid aria-describedby="doc-error">
          <option value="">Choisir…</option>
          <option value="passport">Passeport</option>
        </Select>
        <small id="doc-error">Choisissez le passeport ou la carte de séjour.</small>
      </>,
    );
    const trigger = screen.getByRole("combobox", { name: "Pièce d’identité" });
    expect(trigger).toHaveAttribute("aria-invalid", "true");
    expect(trigger).toHaveAccessibleDescription("Choisissez le passeport ou la carte de séjour.");
  });
});
