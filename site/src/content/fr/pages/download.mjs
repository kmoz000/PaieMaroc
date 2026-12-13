import { DOWNLOADS, SITE, downloadUrl } from "../../../../config/site.mjs";
import { h, icon } from "../../../templates/helpers.mjs";

export default function download(ctx) {
  const f = DOWNLOADS.files;
  const fileRow = (key, label) => `<li><span>${label}</span><a href="${downloadUrl(key)}"><code>${f[key]}</code></a></li>`;
  const body = `
<header class="page-head">
  <div class="wrap">
    <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › Télécharger</nav>
    <h1>Télécharger Radex Paie &amp; RH</h1>
    <p class="lead">Version ${h(ctx.latestVersion)} pour Windows, macOS et Linux. Gratuit ; vos données restent sur votre poste.</p>
    <p class="small muted" data-os-hint hidden>Nous avons mis en avant la version adaptée à votre système.</p>
  </div>
</header>

<section class="section" aria-label="Paquets d’installation">
  <div class="wrap">
    <div class="note" role="note">
      <strong>Préversions auto-signées.</strong> Les paquets sont signés avec le certificat de Radex, qui n’est pas encore émis par une autorité reconnue : Windows SmartScreen ou macOS Gatekeeper peuvent afficher un avertissement. Vérifiez l’empreinte SHA-256 du fichier (<a href="${downloadUrl("checksums")}">${f.checksums}</a>) avant de l’ouvrir — voir <a href="#verifier">Vérifier un téléchargement</a>.
    </div>
    <div class="dl-grid">
      <article class="card dl-card" data-os="windows" aria-labelledby="dl-win">
        <div class="dl-card__head">${icon("windows")}<h2 id="dl-win">Windows</h2><span class="tag detected">Votre système</span></div>
        <p>Windows 10 version 1903 ou plus récent, Windows 11 — x64.</p>
        <p><strong>Recommandé : paquet MSIX</strong> avec mises à jour automatiques par Windows. Importez d’abord le <a href="#certificat">certificat</a>.</p>
        <a class="btn btn--primary" href="${downloadUrl("appinstaller")}">Installer (MSIX, .appinstaller)</a>
        <a class="btn btn--ghost" href="${downloadUrl("windowsSetup")}">Installateur classique (.exe)</a>
        <ul class="file-list">
          ${fileRow("msix", "Paquet MSIX seul")}
          ${fileRow("certificate", "Certificat de signature")}
        </ul>
      </article>
      <article class="card dl-card" data-os="macos" aria-labelledby="dl-mac">
        <div class="dl-card__head">${icon("apple")}<h2 id="dl-mac">macOS</h2><span class="tag detected">Votre système</span></div>
        <p>macOS 12 Monterey ou plus récent — binaire universel (Apple Silicon et Intel).</p>
        <p>Ouvrez l’image disque et glissez <strong>Radex Paie &amp; RH</strong> dans Applications.</p>
        <a class="btn btn--primary" href="${downloadUrl("macDmg")}">Télécharger pour macOS (.dmg)</a>
        <ul class="file-list">${fileRow("macDmg", "Image disque")}</ul>
      </article>
      <article class="card dl-card" data-os="linux" aria-labelledby="dl-linux">
        <div class="dl-card__head">${icon("linux")}<h2 id="dl-linux">Linux</h2><span class="tag detected">Votre système</span></div>
        <p>Ubuntu 24.04, Debian 13 ou plus récent — x64 (GTK 3, WebKitGTK 4.1).</p>
        <p>Installez avec <code>sudo apt install ./${f.linuxDeb}</code>. Commande : <code>${DOWNLOADS.linuxPackage}</code>.</p>
        <a class="btn btn--primary" href="${downloadUrl("linuxDeb")}">Télécharger pour Linux (.deb)</a>
        <ul class="file-list">${fileRow("linuxDeb", "Paquet Debian")}</ul>
      </article>
    </div>
    <p class="small muted mt-2">Tous les fichiers de la dernière version : <code>${DOWNLOADS.baseUrl}</code> · empreintes : <a href="${downloadUrl("checksums")}">${f.checksums}</a> · copies immuables par version : <code>${DOWNLOADS.versionedUrl("X.Y.Z")}</code></p>
  </div>
</section>

<section class="section section--soft" aria-labelledby="config">
  <div class="wrap">
    <h2 id="config">Configuration requise</h2>
    <div class="table-scroll"><table>
      <thead><tr><th scope="col"></th><th scope="col">Windows</th><th scope="col">macOS</th><th scope="col">Linux</th></tr></thead>
      <tbody>
        <tr><th scope="row">Système</th><td>Windows 10 1903 (build 18362) ou plus, Windows 11</td><td>macOS 12 ou plus</td><td>Ubuntu 24.04 / Debian 13 ou plus récent</td></tr>
        <tr><th scope="row">Processeur</th><td>x64</td><td>Apple Silicon ou Intel</td><td>x64 (amd64)</td></tr>
        <tr><th scope="row">Composants</th><td>WebView2 Runtime (intégré à Windows 11 ; à installer sur Windows 10)</td><td>—</td><td>GTK 3, WebKitGTK 4.1</td></tr>
        <tr><th scope="row">Mémoire</th><td colspan="3">Indicatif : 4 Go de RAM minimum, 8 Go recommandés pour plusieurs milliers de salariés</td></tr>
        <tr><th scope="row">Disque</th><td colspan="3">1 Go libre pour l’application et la base PostgreSQL embarquée, plus vos données et sauvegardes</td></tr>
        <tr><th scope="row">Réseau</th><td colspan="3">Facultatif : mises à jour, synchronisation multi-sites, pointeuses sur le réseau local</td></tr>
      </tbody>
    </table></div>
    <p class="small muted">Au premier démarrage sous Windows, une élévation (UAC) est demandée une fois pour enregistrer le service de base de données local <code>${DOWNLOADS.windowsService}</code>.</p>
  </div>
</section>

<section class="section" aria-labelledby="certificat">
  <div class="narrow">
    <h2 id="certificat">Importer le certificat (Windows, MSIX)</h2>
    <p>Le paquet MSIX ne s’installe que si son certificat est approuvé. À faire <strong>une fois par poste</strong>, en administrateur. Certificat : <a href="${downloadUrl("certificate")}"><code>${f.certificate}</code></a> — sujet <code>${h(DOWNLOADS.certificateSubject)}</code>.</p>
    <ol class="steps">
      <li><strong>Téléchargez</strong> <code>${f.certificate}</code> et vérifiez son empreinte dans <code>${f.checksums}</code>.</li>
      <li><strong>Double-cliquez</strong> sur le fichier, puis <em>Installer le certificat…</em></li>
      <li>Choisissez <strong>Ordinateur local</strong> (droits administrateur requis), puis <em>Placer tous les certificats dans le magasin suivant</em>.</li>
      <li>Sélectionnez <strong>Personnes autorisées</strong> (<em>Trusted People</em>), validez puis terminez.</li>
      <li>Ouvrez <code>${f.appinstaller}</code> : Windows App Installer installe l’application et ses mises à jour.</li>
    </ol>
    <p><strong>Plus simple :</strong> téléchargez <a href="${DOWNLOADS.baseUrl}Installer-certificat-Radex.ps1"><code>Installer-certificat-Radex.ps1</code></a> (à côté du certificat), clic droit › <em>Exécuter avec PowerShell</em>. Sans option, il approuve les signatures Radex pour votre compte (sans droits administrateur) ; avec <code>-PourMSIX</code>, il autorise aussi le paquet MSIX sur le poste (confirmation administrateur). Il vérifie le sujet du certificat et affiche son empreinte SHA-1, à comparer avec : <code>6307FDB21DFAAB95C0CB46D49DBDA7C0D6CD8A17</code>.</p>
<pre><code>powershell -ExecutionPolicy Bypass -File Installer-certificat-Radex.ps1 -PourMSIX</code></pre>
    <p>En ligne de commande (PowerShell administrateur) :</p>
<pre><code>certutil -addstore TrustedPeople ${f.certificate}
# ou
Import-Certificate -FilePath ${f.certificate} -CertStoreLocation Cert:\\LocalMachine\\TrustedPeople</code></pre>
    <p class="small muted">L’installateur classique <code>.exe</code> est signé avec le même certificat Radex ; l’import est facultatif (il fait apparaître l’éditeur « Radex » comme vérifié). SmartScreen peut afficher « Windows a protégé votre ordinateur » : cliquez sur <em>Informations complémentaires</em> puis <em>Exécuter quand même</em> après avoir vérifié l’empreinte.</p>

    <h2 id="gatekeeper">macOS : premier lancement</h2>
    <p>L’application n’est pas encore notariée par Apple. Au premier lancement, macOS peut indiquer qu’il ne peut pas vérifier le développeur :</p>
    <ol class="steps">
      <li>Glissez l’application dans <strong>Applications</strong>, puis ouvrez-la une première fois.</li>
      <li>Ouvrez <strong>Réglages Système › Confidentialité et sécurité</strong>, section Sécurité.</li>
      <li>Cliquez sur <strong>Ouvrir quand même</strong> en face de « Radex Paie &amp; RH », puis confirmez.</li>
    </ol>
    <p class="small muted">Sur les versions anciennes de macOS : clic droit (ou Contrôle-clic) sur l’application › <em>Ouvrir</em>.</p>

    <h2 id="verifier">Vérifier un téléchargement</h2>
    <p>Comparez l’empreinte du fichier avec la ligne correspondante de <a href="${downloadUrl("checksums")}"><code>${f.checksums}</code></a> :</p>
<pre><code># Windows (PowerShell)
Get-FileHash .\\${f.windowsSetup} -Algorithm SHA256
# macOS
shasum -a 256 ${f.macDmg}
# Linux
sha256sum -c --ignore-missing ${f.checksums}</code></pre>
    <p>Le fichier <a href="${downloadUrl("checksums")}"><code>${f.checksums}</code></a> est publié sur <code>paie-dl.radex.ma</code> avec chaque version (dossier <code>latest/</code> et dossier versionné <code>v…/</code>) ; téléchargez-le depuis cette adresse uniquement.</p>
    <h3 id="signatures">Signatures</h3>
    <ul>
      <li><strong>Windows</strong> : l’installateur <code>.exe</code> (Authenticode) et le paquet MSIX sont signés par Radex, sujet <code>${h(DOWNLOADS.certificateSubject)}</code>. Ce certificat est émis par Radex elle-même et non par une autorité publique : vérifiez que l’empreinte de <code>${f.certificate}</code> figure dans <code>${f.checksums}</code>, puis contrôlez la signature dans <em>Propriétés › Signatures numériques</em>, ou en PowerShell : <code>Get-AuthenticodeSignature .\\${f.windowsSetup} | Format-List</code> (le champ <code>SignerCertificate</code> doit indiquer <code>CN=Radex</code>).</li>
      <li><strong>macOS</strong> : l’application est signée avec le certificat de Radex (« Radex Paie RH Code Signing »), sans notarisation Apple : au premier lancement, faites clic droit › Ouvrir (ou Réglages Système › Confidentialité et sécurité › « Ouvrir quand même ») ; vérifiez l’empreinte du <code>.dmg</code> ci-dessus, puis, si vous le souhaitez, <code>codesign --verify --deep --verbose=2 "/Applications/Radex Paie &amp; RH.app"</code>.</li>
      <li><strong>Linux</strong> : vérifiez l’empreinte du paquet <code>.deb</code> avec <code>sha256sum</code> comme ci-dessus.</li>
      <li><strong>Mises à jour automatiques</strong> : le manifeste est signé (Ed25519) et chaque paquet est vérifié par l’application avant installation.</li>
    </ul>
  </div>
</section>

<section class="section section--soft" aria-labelledby="it">
  <div class="narrow">
    <h2 id="it">Déploiement silencieux (services informatiques)</h2>
    <p>Les noms de fichiers de <code>latest/</code> sont stables (cache de 5 minutes). Importez d’abord le certificat (voir ci-dessus) sur chaque poste, en contexte système.</p>
    <h3 id="msix">MSIX — recommandé en parc géré</h3>
    <p>Windows vérifie les mises à jour à chaque lancement et toutes les 8 h, sans invite.</p>
<pre><code># Utilisateur courant, avec mises à jour automatiques
Add-AppxPackage -AppInstallerFile ${downloadUrl("appinstaller")}
# Tous les utilisateurs (provisionné, administrateur)
Add-AppxProvisionedPackage -Online -PackagePath .\\${f.msix} -SkipLicense
# Désinstallation (les données sont conservées)
Get-AppxPackage ${DOWNLOADS.msixIdentity} | Remove-AppxPackage
# Retirer le paquet d’avant le changement de nom, une fois le nouveau installé
Get-AppxPackage ${DOWNLOADS.legacyMsixIdentity} | Remove-AppxPackage</code></pre>
    <p class="small muted">Un paquet provisionné depuis le fichier <code>.msix</code> ne suit pas l’<code>.appinstaller</code> : redéployez chaque version, ou exécutez <code>Add-AppxPackage -AppInstallerFile …</code> par utilisateur. Intune : importez le certificat par un script de plateforme (<code>certutil -addstore TrustedPeople ${f.certificate}</code>, contexte système), puis publiez le MSIX comme application métier (LOB).</p>
    <h3>Installateur .exe — par utilisateur, sans droits administrateur</h3>
<pre><code>${f.windowsSetup} /S
${f.windowsSetup} /S /D=C:\\Users\\Public\\RadexPaieRH
"%LOCALAPPDATA%\\Programs\\RadexPaieRH\\uninstall.exe" /S</code></pre>
    <p>Pour installer les mises à jour sans invite sur tout le parc :</p>
<pre><code>reg add ${DOWNLOADS.policyKey} /v SilentUpdates /t REG_DWORD /d 1 /f</code></pre>
    <p class="small muted"><code>/D=</code> doit être le dernier argument, sans guillemets. N’installez pas les deux variantes (MSIX et .exe) sur un même poste : elles partagent les mêmes données.</p>
    <h3>Linux</h3>
<pre><code>sudo apt install ./${f.linuxDeb}</code></pre>
    <p class="small muted">Le paquet <code>${DOWNLOADS.linuxPackage}</code> remplace l’ancien paquet <code>paie-maroc</code>. Sous Linux, l’application signale les nouvelles versions sans les installer.</p>
  </div>
</section>`;
  return {
    path: "/telecharger/",
    title: "Télécharger pour Windows, macOS et Linux",
    description:
      "Téléchargez Radex Paie & RH gratuitement : MSIX et installateur Windows, DMG macOS, paquet Debian. Certificat, SHA-256 et déploiement silencieux.",
    body,
    priority: "0.9",
  };
}
