import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText, mailtoHref, validateJoinToken, validateSiteTokenFormat } from "./sync-tokens";

function b64url(bytes: Uint8Array | string): string {
  const raw = typeof bytes === "string" ? new TextEncoder().encode(bytes) : bytes;
  let binary = "";
  raw.forEach((b) => (binary += String.fromCharCode(b)));
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// Built exactly like relaysync.JoinToken.String(): "paie1." + b64url(JSON{u,r,t,s,m}).
function joinToken(overrides: Record<string, string> = {}): string {
  const fields = {
    u: "https://relay.radex.ma",
    r: "0123456789abcdef0123456789abcdef",
    t: b64url(new Uint8Array(16).fill(1)),
    s: b64url(new Uint8Array(32).fill(2)),
    m: b64url(new Uint8Array(32).fill(3)),
    ...overrides,
  };
  return "paie1." + b64url(JSON.stringify(fields));
}

describe("validateSiteTokenFormat", () => {
  it("accepts generated and legacy tokens", () => {
    expect(validateSiteTokenFormat("A".repeat(42) + "_")).toBeNull();
    expect(validateSiteTokenFormat("legacy!Token#2024")).toBeNull();
    expect(validateSiteTokenFormat("a".repeat(16))).toBeNull();
    expect(validateSiteTokenFormat("Z".repeat(512))).toBeNull();
  });

  it("gives precise reasons", () => {
    expect(validateSiteTokenFormat("")).toMatch(/vide/);
    expect(validateSiteTokenFormat("abcdefghij klmnop")).toMatch(/espace/);
    expect(validateSiteTokenFormat("abcdefghijklmnop\n")).toMatch(/espace/);
    expect(validateSiteTokenFormat("abcdéfghijklmnopq")).toMatch(/non autorisés/);
    expect(validateSiteTokenFormat("abc\u0001defghijklmnop")).toMatch(/non autorisés/);
    expect(validateSiteTokenFormat("short-token")).toMatch(/trop court \(11 caractères, 16 au minimum\)/);
    expect(validateSiteTokenFormat("a".repeat(513))).toMatch(/trop long/);
  });
});

describe("validateJoinToken", () => {
  it("accepts a token built like the backend, even with line breaks", () => {
    const token = joinToken();
    expect(validateJoinToken(token)).toBeNull();
    expect(validateJoinToken(`  ${token.slice(0, 30)}\n${token.slice(30)}  `)).toBeNull();
  });

  it("explains what is wrong", () => {
    expect(validateJoinToken("   ")).toBe("Collez le jeton d'invitation.");
    expect(validateJoinToken("abc.def")).toMatch(/commencer par « paie1. »/);
    expect(validateJoinToken("paie1.abc$def")).toMatch(/caractères non autorisés/);
    expect(validateJoinToken(joinToken().slice(0, 40))).toMatch(/tronqué|illisible/);
    expect(validateJoinToken("paie1." + b64url("not json"))).toMatch(/illisible/);
    expect(validateJoinToken(joinToken({ u: "pas une url" }))).toMatch(/adresse du relais/);
    expect(validateJoinToken(joinToken({ r: "court" }))).toMatch(/identifiant du groupe/);
    expect(validateJoinToken(joinToken({ t: b64url(new Uint8Array(8)) }))).toMatch(/identifiant du jeton/);
    expect(validateJoinToken(joinToken({ s: b64url(new Uint8Array(31)) }))).toMatch(/secrets incomplets/);
    expect(validateJoinToken("paie1." + "A".repeat(2100))).toMatch(/trop long/);
  });

  it("accepts protocol 2 invitations (paie2., clone or branch) like the backend", () => {
    const v2 = (kind: string) => "paie2." + joinToken({ k: kind }).slice("paie1.".length);
    expect(validateJoinToken(v2("clone"))).toBeNull();
    expect(validateJoinToken(v2("branch"))).toBeNull();
    expect(validateJoinToken(v2("other"))).toMatch(/type d'invitation/);
    expect(validateJoinToken(joinToken({ k: "clone" }))).toMatch(/type d'invitation/);
  });
});

describe("copyText", () => {
  const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  afterEach(() => {
    if (original) Object.defineProperty(navigator, "clipboard", original);
    else delete (navigator as unknown as Record<string, unknown>).clipboard;
    vi.restoreAllMocks();
  });

  function setClipboard(value: unknown) {
    Object.defineProperty(navigator, "clipboard", { value, configurable: true });
  }

  function mockExecCommand(result: boolean) {
    const exec = vi.fn((_command: string) => result);
    (document as unknown as { execCommand: unknown }).execCommand = exec;
    return exec;
  }

  it("uses navigator.clipboard when available", async () => {
    const writeText = vi.fn(async () => undefined);
    setClipboard({ writeText });
    const exec = mockExecCommand(true);
    await expect(copyText("secret")).resolves.toBe(true);
    expect(writeText).toHaveBeenCalledWith("secret");
    expect(exec).not.toHaveBeenCalled();
  });

  it("falls back to a hidden textarea when the clipboard API is missing", async () => {
    setClipboard(undefined);
    let copied = "";
    const exec = vi.fn(() => {
      copied = (document.activeElement as HTMLTextAreaElement | null)?.value ?? document.querySelector("textarea")?.value ?? "";
      return true;
    });
    (document as unknown as { execCommand: unknown }).execCommand = exec;
    await expect(copyText("secret")).resolves.toBe(true);
    expect(exec).toHaveBeenCalledWith("copy");
    expect(copied).toBe("secret");
    expect(document.querySelector("textarea")).toBeNull();
  });

  it("falls back when the clipboard API rejects, and reports total failure", async () => {
    setClipboard({ writeText: vi.fn(async () => { throw new Error("denied"); }) });
    const exec = mockExecCommand(true);
    await expect(copyText("secret")).resolves.toBe(true);
    expect(exec).toHaveBeenCalledWith("copy");
    mockExecCommand(false);
    await expect(copyText("secret")).resolves.toBe(false);
  });
});

describe("mailtoHref", () => {
  it("encodes accents, ampersands, spaces and CRLF line breaks", () => {
    const href = mailtoHref({
      to: "rh@site.ma",
      subject: "Jeton – site Fès & Meknès",
      body: "Bonjour,\nJeton : a+b/c=\n\nSupprimez cet e-mail.",
    });
    expect(href.startsWith("mailto:rh@site.ma?subject=")).toBe(true);
    expect(href).not.toContain("+");
    expect(href).not.toContain(" ");
    expect(href).toContain("F%C3%A8s%20%26%20Mekn%C3%A8s");
    expect(href).toContain("Bonjour%2C%0D%0AJeton%20%3A%20a%2Bb%2Fc%3D%0D%0A%0D%0ASupprimez");
    const url = new URL(href);
    expect(url.searchParams.get("subject")).toBe("Jeton – site Fès & Meknès");
  });

  it("omits empty parts and keeps the @ readable", () => {
    expect(mailtoHref({ to: "a@b.ma", subject: "", body: "" })).toBe("mailto:a@b.ma");
    expect(mailtoHref({ to: "x&y@b.ma", subject: "s", body: "" })).toBe("mailto:x%26y@b.ma?subject=s");
  });
});
