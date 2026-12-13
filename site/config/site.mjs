// Single source of truth for the public site: identity, URLs, download file
// names and legal placeholders. Change a value here and rebuild (`npm run build`).

export const SITE = {
  name: "Radex Paie & RH",
  publisher: "Radex",
  origin: "https://paie.radex.ma",
  contactEmail: "karim@radex.ma",
  securityEmail: "karim@radex.ma",
  themeColor: "#02522A",
  defaultLocale: "fr",
  // Locales actually built. Add "en" once src/content/en/ and strings.en exist.
  locales: ["fr"],
};

// Brand icon used for the header, favicons, OpenGraph image and Store logos.
// To swap: replace src/static/assets/brand/icon.svg (or point this at another
// SVG) and run `npm run images`.
export const BRAND = {
  iconSvg: "src/static/assets/brand/icon.svg",
};

// Downloads — published by the `downloads` job of the (private) release workflow
// (R2 bucket radex-paierh, root latest/ and vX.Y.Z/). The rebrand renamed the
// files from PaieMaroc-* to RadexPaieRH-*: only this block needs to change if
// they are renamed again.
export const DOWNLOADS = {
  baseUrl: "https://paie-dl.radex.ma/latest/",
  versionedUrl: (version) => `https://paie-dl.radex.ma/v${version}/`,
  files: {
    appinstaller: "RadexPaieRH.appinstaller",
    msix: "RadexPaieRH-Windows-x64.msix",
    windowsSetup: "RadexPaieRH-Windows-x64-Setup.exe",
    macDmg: "RadexPaieRH-macOS-universal.dmg",
    linuxDeb: "RadexPaieRH-Linux-amd64.deb",
    certificate: "RadexPaieRH.cer",
    checksums: "SHA256SUMS.txt",
  },
  msixIdentity: "Radex.PaieRH",
  legacyMsixIdentity: "PaieMaroc",
  certificateSubject: "CN=Radex, O=Radex, E=karim@radex.ma, C=MA",
  windowsService: "RadexPaieRHDB",
  policyKey: "HKLM\\Software\\Policies\\RadexPaieRH",
  linuxPackage: "radex-paierh",
  updateManifest: "https://paie-updates.radex.ma/stable/manifest.json",
  relayHost: "paie-relay.radex.ma",
};

export const downloadUrl = (key) => DOWNLOADS.baseUrl + DOWNLOADS.files[key];

// Legal identity. An unset field is `null`: pages then OMIT the line, clause
// or table row that would show it (see `{{#if key}}…{{/if}}` in the legal
// Markdown and `optional()` in templates). The build fails if any placeholder
// text reaches dist/. README.md lists the unset fields and where they appear.
export const LEGAL = {
  companyName: null,
  legalForm: null,
  capital: null,
  address: "N° 101, Hay Soussi, 86356 Aït Melloul, Maroc",
  rc: null,
  ice: null,
  ifNumber: null,
  patente: null,
  director: null,
  phone: "+212 709 251 456",
  cndp: null,
  court: null,
  licenceScope: null,
  warrantyPeriod: null,
  relayRetention: null,
  contactRetention: null,
  mailProvider: "Zoho Mail (Zoho Corporation)",
  cndpTransfer: null,
  lastUpdated: "12 décembre 2026",
};

/** True when a LEGAL field has a real value. */
export const isSet = (value) => typeof value === "string" && value.trim() !== "";

// Structured postal address for JSON-LD (same as LEGAL.address).
export const ORG_ADDRESS = {
  streetAddress: "N° 101, Hay Soussi",
  postalCode: "86356",
  addressLocality: "Aït Melloul",
  addressRegion: "Souss-Massa",
  addressCountry: "MA",
};

// Positioning (nominative use of third-party marks only, with disclaimer).
export const SAGE_DISCLAIMER = "Sage et Sage 100 sont des marques de The Sage Group plc ; Radex n’est pas affilié à Sage.";
