// Contextual help texts (« ? » popovers) without legal figures. Rules and
// figures applied by the engine live in rules/legal-catalog.ts (LegalTip).
export type HelpTopic = "navette" | "relayToken";

export const HELP_TEXTS: Record<HelpTopic, { title: string; body: string[] }> = {
  navette: {
    title: "Codes de la navette",
    body: [
      "P présent · REPO repos hebdomadaire · RCP récupération · CGE congé · JF jour férié · CGS congé sans solde · MAL maladie · ABS absence · MAT maternité · CN congé de naissance.",
      "Au clavier : P, R, K, C, J, S, M, A, T, N. Vous pouvez coller une plage depuis un tableur ; les valeurs inconnues sont signalées.",
    ],
  },
  relayToken: {
    title: "Jetons de synchronisation",
    body: [
      "Un jeton de site est un secret aléatoire (256 bits) partagé entre deux installations ; il ne transite qu’en HTTPS, ou en HTTP sur un réseau local ou le tunnel WireGuard.",
      "Un jeton d’invitation du relais n’accepte qu’un nombre limité d’utilisations ; révoquez un membre pour lui retirer l’accès.",
    ],
  },
};
