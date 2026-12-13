import { LEGAL, SITE, isSet } from "../../../../config/site.mjs";
import { h } from "../../../templates/helpers.mjs";

export default function support() {
  const body = `
<header class="page-head">
  <div class="wrap">
    <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › Support</nav>
    <h1>Support</h1>
    <p class="lead">Un problème, une question sur un calcul ou un format de fichier ? Voici comment obtenir de l’aide rapidement.</p>
  </div>
</header>
<section class="section" aria-label="Obtenir de l’aide">
  <div class="wrap">
    <div class="grid grid--3">
      <article class="card"><h2 class="feature-title">1. Consultez la FAQ</h2><p>Installation, avertissements Windows / macOS, sauvegardes, CNSS, synchronisation : les réponses aux questions fréquentes.</p><a href="/faq/">Lire la FAQ</a></article>
      <article class="card"><h2 class="feature-title">2. Contactez-nous</h2><p>Par le <a href="/contact/">formulaire de contact</a> (objet « Support technique »), à <a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a>${isSet(LEGAL.phone) ? ` ou au <a href="tel:${LEGAL.phone.replace(/[^+\d]/g, "")}">${h(LEGAL.phone)}</a>` : ""}.</p><p class="small muted">N’envoyez jamais de données de paie (salaires, CIN, RIB) par e-mail sans en avoir convenu avec nous.</p></article>
      <article class="card"><h2 class="feature-title">3. Signalez un bogue</h2><p>Par le <a href="/contact/">formulaire de contact</a> (objet « Support technique ») ou à <a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a> : indiquez la version installée, le système et les étapes pour reproduire. Joignez des captures sans données personnelles. Vulnérabilité : voir <a href="/securite/#signalement">Sécurité</a>.</p></article>
    </div>
  </div>
</section>
<section class="section" aria-labelledby="diag">
  <div class="narrow prose">
    <h2 id="diag">Préparer votre demande</h2>
    <p>Pour un diagnostic rapide, indiquez :</p>
    <ul>
      <li>la <strong>version</strong> de l’application (Paramètres › Mises à jour) et le système (Windows 10/11, macOS, Linux) ;</li>
      <li>le <strong>mode d’installation</strong> : MSIX, installateur .exe, DMG ou .deb ;</li>
      <li>l’<strong>écran</strong> concerné, les étapes pour reproduire et le message d’erreur exact (une capture d’écran sans données personnelles suffit) ;</li>
      <li>pour un export CNSS ou bancaire : le contrôle signalé par l’application, ou le message de rejet de la CNSS / de la banque.</li>
    </ul>
    <h2 id="sauvegardes">Sauvegarder avant toute intervention</h2>
    <p>Avant une manipulation importante (restauration, réinstallation, changement de poste), créez une sauvegarde : <strong>Paramètres › Sauvegarde &amp; données</strong>. Conservez le fichier <code>.paiebak</code> sur un support externe ou un partage sécurisé.</p>
    <p>L’application sauvegarde aussi automatiquement la base avant chaque nouvelle version, dans le dossier <code>sauvegardes-mises-a-jour</code> du dossier de données :</p>
    <ul>
      <li>Windows : <code>%APPDATA%\\RadexPaieRH</code> (et <code>%ProgramData%\\RadexPaieRH\\postgres</code> pour la base)</li>
      <li>macOS : <code>~/Library/Application Support/RadexPaieRH</code></li>
      <li>Linux : <code>~/.config/RadexPaieRH</code></li>
    </ul>
    <h2 id="problemes-connus">Problèmes connus</h2>
    <div class="table-scroll"><table>
      <thead><tr><th scope="col">Sujet</th><th scope="col">État</th><th scope="col">Contournement</th></tr></thead>
      <tbody>
        <tr><td>Avertissement SmartScreen / Gatekeeper (paquets auto-signés)</td><td>Attendu</td><td><a href="/telecharger/#certificat">Importer le certificat</a> ou <a href="/telecharger/#gatekeeper">ouvrir quand même</a> après vérification SHA-256</td></tr>
        <tr><td>Windows 10 sans WebView2 : fenêtre blanche au lancement</td><td>Prérequis</td><td>Installer le WebView2 Runtime de Microsoft</td></tr>
        <tr><td>Changement de nom de l’application (macOS)</td><td>Attendu</td><td>Réépingler l’icône du Dock ; macOS redemande les autorisations réseau local et dossiers</td></tr>
        <tr><td>MSIX : le paquet d’avant le changement de nom reste installé</td><td>Attendu</td><td>Après installation du nouveau : commande de retrait sur la page <a href="/telecharger/#msix">Télécharger</a> (données conservées)</td></tr>
        <tr><td>Linux : pas de mise à jour automatique</td><td>Par conception</td><td>L’application signale la nouvelle version ; installez le nouveau .deb</td></tr>
        <tr><td>Synchronisation : un poste ancien ignore certains types de modification</td><td>Par conception</td><td>Mettre tous les postes d’un groupe à la même version</td></tr>
      </tbody>
    </table></div>
    <p class="small muted">Liste mise à jour à chaque version : voir aussi les <a href="/changelog/">nouveautés</a>.</p>
  </div>
</section>`;
  return {
    path: "/support/",
    title: "Support",
    description: "Obtenir de l’aide sur Radex Paie & RH : contact, délais de réponse, informations de diagnostic, sauvegardes et problèmes connus.",
    body,
    priority: "0.7",
  };
}
