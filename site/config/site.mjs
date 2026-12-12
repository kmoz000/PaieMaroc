// Single source of truth for the public site: identity, URLs, download file
// names and legal placeholders. Change a value here and rebuild (`npm run build`).

export const SITE = {
  name: "Radex Paie & RH",
  formerName: "PaieMaroc",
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

// Every legal placeholder shown on the site. Listed again in README.md.
const TODO = (what) => `[À COMPLÉTER : ${what}]`;
export const LEGAL = {
  companyName: TODO("raison sociale"),
  legalForm: TODO("forme juridique"),
  capital: TODO("capital social"),
  address: TODO("adresse du siège social"),
  rc: TODO("RC (registre du commerce)"),
  ice: TODO("ICE"),
  ifNumber: TODO("IF (identifiant fiscal)"),
  patente: TODO("n° de taxe professionnelle"),
  director: TODO("directeur de la publication"),
  phone: TODO("téléphone"),
  cndp: TODO("n° de déclaration / autorisation CNDP"),
  court: TODO("tribunal de commerce compétent, ex. tribunal de commerce de Casablanca"),
  licenceScope: TODO("périmètre de la licence : par installation, par organisation ou nombre de postes / sites selon l’offre"),
  warrantyPeriod: TODO("durée de la garantie, ex. 90 jours"),
  relayRetention: TODO("durée d’inactivité avant suppression d’un groupe, ex. 12 mois"),
  contactRetention: TODO("durée de conservation des messages, ex. 3 ans"),
  mailProvider: TODO("fournisseur de messagerie de radex.ma"),
  cndpTransfer: TODO("n° d’autorisation CNDP de transfert à l’étranger, le cas échéant"),
  lastUpdated: "12 décembre 2026",
};

// Pricing is not decided yet: shown as placeholders on /tarifs.
export const PRICING_IS_PLACEHOLDER = true;
