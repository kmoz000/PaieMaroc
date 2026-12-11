import { describe, expect, it } from "vitest";
import { insertAt, templateIdFromTitle, unknownPlaceholders } from "./template-editor";
import { sortChecks } from "./system-settings";

describe("template editor helpers", () => {
  it("builds safe ids from French titles", () => {
    expect(templateIdFromTitle("Ordre de mission")).toBe("ordre_de_mission");
    expect(templateIdFromTitle("Attestation d'hébergement — été")).toBe("attestation_d_hebergement_ete");
    expect(templateIdFromTitle("A")).toMatch(/^modele_/);
  });

  it("flags unknown placeholders only", () => {
    const known = [{ key: "salarie.nom", label: "Nom", example: "X" }];
    expect(unknownPlaceholders("{{salarie.nom}} {{ salarie.nom }} {{secret}}", known)).toEqual(["secret"]);
  });

  it("inserts a placeholder at the caret", () => {
    expect(insertAt("Bonjour !", 8, 8, "{{x}}")).toEqual({ value: "Bonjour {{x}}!", caret: 13 });
  });
});

describe("system permissions", () => {
  it("lists blocking checks first", () => {
    const sorted = sortChecks([
      { id: "a", label: "A", status: "ok", detail: "", canRequest: false },
      { id: "b", label: "B", status: "missing", detail: "", canRequest: true },
      { id: "c", label: "C", status: "warning", detail: "", canRequest: true },
    ]);
    expect(sorted.map((c) => c.id)).toEqual(["b", "c", "a"]);
  });
});
