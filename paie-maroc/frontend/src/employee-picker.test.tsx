import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { EmployeePicker, type PickerEmployee } from "./employee-picker";

const people: PickerEmployee[] = [
  { id: "EMP-1", firstName: "Mahdi", lastName: "Alaoui", cin: "AB123456", cnss: "123456789" },
  { id: "EMP-2", firstName: "Salma", lastName: "Bennani" },
];

function Harness() {
  const [query, setQuery] = useState("");
  const [id, setId] = useState("");
  const matches = people.filter((p) => `${p.firstName} ${p.lastName} ${p.id}`.toLowerCase().includes(query.toLowerCase()));
  return (
    <>
      <EmployeePicker label="Collaborateur" placeholder="Nom, matricule, CIN ou CNSS" query={query} setQuery={setQuery}
        matches={matches} selected={people.find((p) => p.id === id)} onSelect={setId} />
      <output data-testid="chosen">{id}</output>
    </>
  );
}

describe("EmployeePicker", () => {
  it("shows the match under the field and selects it on click (the « Mahdi » case)", () => {
    render(<Harness />);
    const input = screen.getByRole("combobox", { name: "Collaborateur" });
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value: "Mahdi" } });
    const options = screen.getAllByRole("option");
    expect(options).toHaveLength(1);
    expect(options[0]).toHaveTextContent("Alaoui Mahdi");
    fireEvent.mouseDown(options[0]);
    expect(screen.getByTestId("chosen")).toHaveTextContent("EMP-1");
    expect(input).toHaveValue("Alaoui Mahdi · EMP-1");
  });

  it("selects with the keyboard and says when nothing matches", () => {
    render(<Harness />);
    const input = screen.getByRole("combobox", { name: "Collaborateur" });
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value: "zzz" } });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    fireEvent.change(input, { target: { value: "a" } });
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getByTestId("chosen")).toHaveTextContent("EMP-2");
  });
});
