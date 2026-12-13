import { describe, expect, it } from "vitest";
import { scrubMessage, scrubStack } from "../src/scrub";

const SECRETS = ["BE152487", "AB123456", "168764720", "011780000012345678901234", "karim.benali@atlas.ma", "Benali", "BENALI",
  "Karim", "kimo", "12 345,67", "6 000", "8450.00", "Atlas Conseil", "كريم", "بنعلي", "850", "75 DH"];

describe("server scrubber", () => {
  it("removes payroll identifiers, names, emails, amounts and home paths", () => {
    const input = [
      `pq: duplicate key value violates unique constraint "employees_cin_key" (SQLSTATE 23505)`,
      "DETAIL: Key (cin)=(BE152487) already exists.",
      "salarié Karim BENALI (CIN AB123456, CNSS 168764720) RIB 011 780 000012345678901234 — karim.benali@atlas.ma",
      "net 12 345,67 MAD, brut 8450.00, plafond 6 000 MAD dans C:\\Users\\kimo\\AppData\\Roaming\\RadexPaieRH\\paie.db",
      "société « Atlas Conseil » /Users/kimo/Library/Application Support/RadexPaieRH/x.json",
      "salarié nommé Benali. lookup Benali(AT-0018) failed, utilisateur Karim.Benali bloqué",
      "الموظف كريم بنعلي غير موجود",
      "prime 850 MAD, indemnité 75 DH",
    ].join("\n");
    const out = scrubMessage(input);
    for (const secret of SECRETS) expect(out).not.toContain(secret);
    expect(out).toContain("SQLSTATE 23505");
    expect(out).toContain("<path>/paie.db");
    expect(out).toContain("<email>");
  });

  it("keeps the shape of ordinary errors and versions", () => {
    expect(scrubMessage("TypeError: Cannot read properties of undefined (reading 'name')")).toBe("TypeError: Cannot read properties of undefined (…)");
    expect(scrubMessage("version 1.25.3 refused")).toBe("version 1.25.3 refused");
    expect(scrubMessage("pq: errors.New failed in (*App).Run")).toBe("pq: errors.New failed in (…).Run");
  });

  it("keeps only stack frames, made relative", () => {
    const stack = [
      "panic: salarié Karim Benali introuvable",
      "goroutine 7 [running]:",
      "main.(*App).CalculatePayroll(0xc0001, {0xc0002, 0x3})",
      "\t/Users/kimo/Desktop/kmoz000/PaieMaroc/paie-maroc/app.go:362 +0x1d",
      "github.com/jackc/pgx/v5.(*Conn).Query(...)",
      "\t/Users/kimo/go/pkg/mod/github.com/jackc/pgx/v5@v5.7.1/conn.go:12 +0x4",
      "    at renderPayslip (wails://wails/assets/index-abc.js?v=karim:12:34)",
      "renderRow@wails://wails/assets/index-abc.js:5:6",
    ].join("\n");
    const out = scrubStack(stack);
    expect(out).not.toMatch(/kimo|Karim|Benali|0xc0001/);
    expect(out).toContain("paie-maroc/app.go:362");
    expect(out).toContain("github.com/jackc/pgx/v5@v5.7.1/conn.go:12");
    expect(out).toContain("at renderPayslip (index-abc.js:12:34)");
    expect(out).toContain("renderRow@index-abc.js:5:6");
  });
});
