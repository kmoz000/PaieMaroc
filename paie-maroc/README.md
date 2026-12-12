# Application Radex Paie & RH

Application Wails 2 (Go, React et TypeScript). Le domaine est isolé dans `internal/payroll`, `internal/cnss`, `internal/exporter`, `internal/auth`, `internal/attendance`, `internal/pointerservice` et `internal/store`; `app.go` expose uniquement la frontière bureau.

## Commandes

```bash
make dev       # application avec rechargement à chaud
make test      # tests Go/React, race detector et build TypeScript
make lint      # gofmt, go vet, audit npm, tests et build TypeScript
make build     # paquet natif dans build/bin/
```

## Paie et RH (barème MA-2026)

- **Composition de la paie** : brut saisi, salaire de base (prorata sur 26 jours, heures supplémentaires 25/50/100 % sur 191 h, prime d'ancienneté art. 350 automatique) ou **net cible** (calcul net → brut). Rubriques variables (primes imposables, indemnités exonérées, retenues), mutuelle salariale (déductible de l'IR) et patronale.
- **Cotisations** : CNSS 4,48 % / 8,98 % plafonnée à 6 000 MAD, AMO 2,26 % / 4,11 %, allocations familiales 6,40 %, TFP 1,60 %, CIMR (part patronale ×1,3). IR au barème annuel avec frais professionnels et réduction pour charges de famille selon l'année (360 / 500 / 600 MAD par personne).
- **Clôture** : un mois clôturé fige les données saisies (instantané); la réouverture rétablit les données courantes.
- **Sorties** : bulletin au format Sage Paie avec cumuls annuels, livre de paie mensuel (rubriques × salariés), e-BDS CNSS, virements SIMT/ISO 20022, OD de paie **Sage 100 Comptabilité i7** ([guide d'import](docs/sage-100-i7-import.md)).
- **RH** : état navette mensuel, congés, attestations de travail et de salaire, certificat de travail, reçu pour solde de tout compte (indemnité de licenciement art. 53, congés non pris, préavis), tableau de bord.
- **Paramètres société** : raison sociale, ICE, IF, RC, n° CNSS, RIB et plan de comptes Sage.

Les fichiers CSV sont importés en lots de 5 000 lignes. La base PostgreSQL 17 (binaires épinglés, `make postgres`) tourne en service local, n'écoute que sur localhost et les listes sont paginées par curseur. Les tests Go démarrent un cluster jetable : `make test`, ou `PAIEMAROC_PG_BIN=<dossier bin> go test ./...`. Les exports massifs sont écrits en flux; SIMT500 est découpé à 99 999 opérations par fichier.

La génération e-BDS demande uniquement le fichier préétabli CNSS du mois. Radex Paie & RH rapproche ensuite ce fichier avec la période active enregistrée, détecte les nouveaux entrants et produit le BDS contrôlé sans second fichier de saisie.

Au premier lancement, l’application exige la création d’un administrateur local. Les salariés sont uniques, tandis que les jours, salaires et avances sont enregistrés par mois. Une nouvelle période peut reprendre la précédente; une clôture peut être rouverte ou supprimée par un administrateur.

Le module de présence configure plusieurs pointeuses ZKTeco selon leur famille (`standalone`, `adms` ou `biotime`). Le MB10-VL est le profil prioritaire. Radex Paie & RH conserve les identifiants de liaison et les événements utiles, jamais les gabarits de visage ou d’empreinte.

La passerelle Pointeuses distingue trois chemins : lecture Standalone sortante sur le LAN, collecteur PUSH/ADMS entrant après consentement pare-feu, et accès distant par WireGuard en espace utilisateur. WireGuard ne crée ni interface noyau ni route système; seules les pointeuses explicitement marquées « Tunnel privé » utilisent les sous-réseaux autorisés. Voir [`docs/POINTER_CONNECTIVITY.md`](docs/POINTER_CONNECTIVITY.md).

## Synchronisation multi-sites (relais)

Paramètres › Synchronisation : groupe d’instances (siège, sites, postes jumeaux) relié par le relais chiffré de bout en bout (`relay/`, protocole dans [`relay/PROTOCOL.md`](../relay/PROTOCOL.md)). Sont synchronisés : paramètres société, sites (création, modification, suppression), salariés, mois (création, saisies, **clôture avec instantanés figés identiques sur chaque poste**, réouverture, suppression), navette, congés, pointages des pointeuses (liés à un salarié, par lots, au débit du relais) et corrections de pointage avec leur journal. Toutes les instances d’un groupe doivent utiliser une version qui connaît ces types de modification (une version plus ancienne les ignore).

- **Admission** : par défaut le propriétaire et les administrateurs admettent les nouveaux postes ; le propriétaire peut activer « Seul le propriétaire peut admettre de nouvelles instances » (règle signée, appliquée par le relais et les clients).
- **Sauvegardes chiffrées (offre premium)** : visibles une fois activées par l’opérateur pour le groupe ; sauvegarde complète `.paiebak` chiffrée avec la clé du groupe (le relais ne peut pas la lire), liste, restauration (copie de sécurité locale d’abord, fichier téléchargé dans `<données>/sauvegardes-relais/`), suppression (propriétaire ou administrateur de tous les sites), envoi quotidien automatique optionnel (désactivé par défaut, 7 dernières sauvegardes automatiques conservées), 32 Mo au plus par sauvegarde.
- **Quitter / réinitialiser la synchronisation** : efface l’identité de ce poste (`<données>/relay/identity.json`), son curseur et ses modifications non envoyées ; les données de paie restent. Le poste peut ensuite rejoindre un groupe avec un nouveau jeton (nouveau membre ; une identité révoquée reste révoquée).

## Changement de nom (PaieMaroc → Radex Paie & RH)

Nom affiché « Radex Paie & RH », éditeur Radex (karim@radex.ma) ; fichiers et identifiants `RadexPaieRH` (`RadexPaieRH.exe`, bundle macOS `ma.radex.paierh`, paquet Debian `radex-paierh`, identité MSIX `Radex.PaieRH`). Les installations existantes sont migrées sans perte de données :

- **Dossier de données** : `<config>/PaieMaroc` (`%APPDATA%`, `~/Library/Application Support`, `~/.config`) est renommé en `<config>/RadexPaieRH` au démarrage, en premier dans `main()` (avant l’updater, dont l’état y vit) : PostgreSQL (macOS/Linux), `printing.json`, modèles de signature, identité de synchronisation, `updates/`, sauvegardes. Le serveur PostgreSQL de l’ancien dossier est arrêté d’abord (agent launchd `ma.paiemaroc.postgres` retiré, `pg_ctl stop` ou SIGINT) ; si le renommage échoue, copie vérifiée (SHA-256 fichier par fichier) puis l’ancien dossier est gardé sous `PaieMaroc.migre-<date>`. Marqueur : `migration-radex.json`. En cas d’échec, l’application continue sur l’ancien dossier, avec ses anciens noms de service, et réessaie au démarrage suivant. Jamais de base vide créée à côté d’une base existante.
- **Après une mise à jour automatique** depuis 0.4.x, la migration attend que la nouvelle version soit validée (« saine ») : tant qu’un retour arrière vers l’ancienne version reste possible, tout reste en place.
- **PostgreSQL** : agent launchd `ma.radex.paierh.postgres` (macOS) ; sous Windows, `%ProgramData%\PaieMaroc\postgres` + service `PaieMarocDB` deviennent `%ProgramData%\RadexPaieRH\postgres` + `RadexPaieRHDB` par un seul script élevé (une invite UAC) : arrêt de l’ancien service, déplacement, enregistrement et démarrage du nouveau, puis suppression de l’ancien ; tout échec remet l’ancien service et l’ancien dossier en place. Le rôle et la base restent `paiemaroc` (invisibles, internes au cluster).
- **Programme** : une mise à jour automatique remplace le programme à son emplacement actuel. Sous Windows, `PaieMaroc.exe` reste dans `%LOCALAPPDATA%\Programs\PaieMaroc` (un dossier ne peut pas être renommé pendant que le programme s’exécute) ; une fois la version validée, les raccourcis deviennent « Radex Paie & RH » et l’entrée « Applications installées » est renommée. Le nouvel installateur `.exe` supprime l’ancienne installation (fichiers programme, raccourcis, entrée, règle pare-feu) en gardant les données. Sous macOS, `/Applications/PaieMaroc.app` est renommé `Radex Paie & RH.app` une fois la version validée, puis relancé ; une icône du Dock épinglée sur l’ancien nom peut devoir être réépinglée, et macOS redemande les autorisations (réseau local, dossiers) car l’identifiant du bundle change.
- **MSIX** : nouvelle identité = nouvelle application. Installer une fois `RadexPaieRH.appinstaller` (les données, dans les vrais `%APPDATA%`/`%ProgramData%`, sont reprises), puis supprimer l’ancien paquet (`Get-AppxPackage PaieMaroc | Remove-AppxPackage`).
- **À savoir** : le thème et les brouillons de modèles non enregistrés (stockage local de la WebView) repartent de zéro sur macOS et après une réinstallation Windows ; l’ancien désinstallateur 0.4.x ne supprime pas le service `RadexPaieRHDB` (le nouvel installateur/désinstallateur le fait) ; ne relancez pas une ancienne copie (`PaieMaroc.app`, ancien paquet MSIX) après la migration : elle démarrerait une base vide sous l’ancien nom.
- **Linux** : le paquet `radex-paierh` remplace `paie-maroc` (`Replaces`/`Conflicts`), commande `radex-paierh`.
- **Variables d’environnement** : `RADEXPAIERH_DATA_DIR` (ou l’ancien `PAIEMAROC_DATA_DIR`) isole un dossier de données de test, jamais migré ; idem `_PG_MODE`, `_PG_BIN`, `_PG_ARCHIVE`, `_SILENT_UPDATES`. Les variables de la suite e2e gardent le préfixe `PAIEMAROC_E2E_`.
- **Inchangés (compatibilité)** : URL du manifeste et clés de plateforme de l’updater, clé ed25519, racine `PaieMaroc.app` des archives macOS et noms d’objets `PaieMaroc.exe.xz` / `PaieMaroc.app.tar.xz`, en-tête des sauvegardes `.paiebak` (`paiemaroc-backup`), chaînes du protocole de synchronisation, chemin du module Go, clés `localStorage` (`paiemaroc.*`, propres à chaque WebView de toute façon).
- **Icône** : `node scripts/make-icons.mjs [icone.svg|png] [petite.svg|png]` régénère `build/appicon.png`, `build/windows/icon.ico`, les ressources MSIX et les logos de l’interface (sources dans `build/branding/`).

## Mises à jour automatiques

Les versions publiées (`-ldflags "-X main.version=x.y.z"`, posé par `release.yml`) vérifient au démarrage puis toutes les 6 h le manifeste `https://updates.valorisystems.com/stable/manifest.json` (simple GET, User-Agent `RadexPaieRH/<version>`, aucune donnée utilisateur). Les builds `dev` (`wails dev`, tests) n’exécutent jamais l’updater.

- **Confiance** : le manifeste est une enveloppe `{payload, signature}` signée ed25519; la signature est vérifiée avant toute lecture. Clé publique : `internal/updater/pubkey.go` (vide ou invalide = updater désactivé). Les versions ≤ version courante, les URL non relatives et les empreintes SHA-256 incorrectes sont refusées. Le manifeste porte une date `expires` signée (30 jours par défaut, ±10 min de tolérance) contre la relecture d’un ancien manifeste : une fois expiré, l’application affiche « informations périmées » (état `stale`, pas une erreur) et ne télécharge rien. **Il faut donc re-signer au moins tous les 30 jours** même sans nouvelle version : `go run ./scripts/mkupdate resign -in manifest.json -out manifest.json` (avec `UPDATE_SIGNING_KEY`), puis renvoyer `stable/manifest.json` (`Cache-Control: no-cache`).
- **Paquets** : Windows = l’exécutable signé exact (`RadexPaieRH.exe`); macOS = tar canonique du paquet `.app`, toujours enraciné sous `PaieMaroc.app` (format historique, lu par les versions antérieures ; ordre trié, dates/propriétaires neutres, sans attributs étendus), car la signature ad hoc scelle tout le paquet. Correctifs `pmdiff1` (algorithme bsdiff, flux xz, `internal/updater/delta`) depuis les 3 versions précédentes, sinon téléchargement complet `.xz`; l’empreinte finale est toujours vérifiée.
- **Application** : téléchargement en arrière-plan, préparation à côté de l’installation (`RadexPaieRH.exe.new`, `Radex Paie & RH.app.new` vérifié par `codesign`), bandeau « Mise à jour prête — redémarrer ». Le remplacement se fait au redémarrage, en premier dans `main()`; la version précédente est gardée en `.old`. Avant la première ouverture de la base, la nouvelle version sauvegarde la base intacte dans `<données>/sauvegardes-mises-a-jour/`. Si elle n’atteint pas l’état sain (base ouverte + interface chargée) en deux démarrages, l’ancienne version est restaurée et la version fautive n’est plus proposée.
- **Avis seulement** : Linux (.deb), dossier non modifiable, macOS lancé depuis le DMG ou via App Translocation.
- **Publication** : job `updates` de `release.yml` avec `go run ./scripts/mkupdate` (`release`, `manifest`, `sign`, `verify`); secrets `UPDATE_SIGNING_KEY` (graine ed25519 base64), `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_ENDPOINT`. Sans ces secrets le job est ignoré. `go run ./scripts/mkupdate keygen` génère une nouvelle paire de clés.
- **Installation silencieuse des mises à jour** : réglage « Installer les mises à jour automatiquement » (Paramètres › Mises à jour, désactivé par défaut). La mise à jour reste téléchargée, vérifiée (signature + SHA-256), installée au démarrage suivant avec sauvegarde et retour arrière automatiques ; seul le bandeau de redémarrage disparaît. Stratégie IT prioritaire : `HKLM\Software\Policies\RadexPaieRH`, DWORD `SilentUpdates` (`1` = imposé, `0` = interdit), sinon la même valeur sous `HKCU`, sinon la variable `RADEXPAIERH_SILENT_UPDATES=1|0` (tests). Les anciens noms `Software\Policies\PaieMaroc` et `PAIEMAROC_SILENT_UPDATES` restent lus. Paramètres affiche alors la stratégie qui contrôle le réglage. Préférence stockée dans `<données>/updates/preferences.json`.
- **Paquet MSIX** : l’updater intégré est inactif (détection `GetCurrentPackageFullName`) ; Windows App Installer installe les nouvelles versions, Paramètres l’indique avec la version installée.
- **Sauvegarde avant la première ouverture d’une nouvelle version, quel que soit le mode d’installation** : la dernière version ayant ouvert la base est notée dans `<données>/updates/database-version.json`. Au démarrage d’une version différente (mise à jour MSIX, réinstallation), la base est sauvegardée telle quelle dans `<données>/sauvegardes-mises-a-jour/` avant toute migration, puis un avis unique indique le chemin. Une version déjà sauvegardée par l’updater intégré n’est pas sauvegardée deux fois ; un échec de sauvegarde bloque l’ouverture (base non modifiée) et sera retenté au démarrage suivant.

## Déploiement silencieux (IT)

Téléchargements (noms stables, cache 5 min) : `https://get.valorisystems.com/paie-rh/latest/` — `RadexPaieRH-Windows-x64.msix`, `RadexPaieRH.appinstaller`, `RadexPaieRH-Windows-x64-Setup.exe`, `RadexPaieRH-macOS-universal.dmg`, `RadexPaieRH-Linux-amd64.deb`, `RadexPaieRH.cer`, `SHA256SUMS.txt`. Les anciens fichiers `PaieMaroc-*` de `latest/` ne sont plus mis à jour (le `PaieMaroc.appinstaller` reste celui de l’ancien paquet). Copies immuables : `https://get.valorisystems.com/paie-rh/vX.Y.Z/` (mêmes noms, sans `.appinstaller`).

Prérequis Windows : WebView2 Runtime (intégré à Windows 11 ; à déployer sur Windows 10, le paquet MSIX ne l’installe pas). MSIX : Windows 10 1903 (build 18362) ou plus récent.

**1. Faire confiance au certificat** (auto-signé, sujet `CN=Radex, O=Radex, E=karim@radex.ma, C=MA`), une fois par poste, en administrateur — requis pour le MSIX :

```powershell
certutil -addstore TrustedPeople RadexPaieRH.cer
# ou : Import-Certificate -FilePath RadexPaieRH.cer -CertStoreLocation Cert:\LocalMachine\TrustedPeople
```

**2a. MSIX (recommandé en parc géré)** — mises à jour silencieuses par Windows : à chaque lancement et en tâche de fond toutes les 8 h, sans invite, uniquement vers une version supérieure.

```powershell
# Utilisateur courant, avec mises à jour automatiques :
Add-AppxPackage -AppInstallerFile https://get.valorisystems.com/paie-rh/latest/RadexPaieRH.appinstaller
# Tous les utilisateurs (provisionné, administrateur ; installé à la prochaine ouverture de session) :
Add-AppxProvisionedPackage -Online -PackagePath .\RadexPaieRH-Windows-x64.msix -SkipLicense
# Désinstallation (les données restent dans %APPDATA%\RadexPaieRH et %ProgramData%\RadexPaieRH) :
Get-AppxPackage Radex.PaieRH | Remove-AppxPackage
# Ancien paquet d’avant le changement de nom, une fois le nouveau installé :
Get-AppxPackage PaieMaroc | Remove-AppxPackage
```

Un paquet provisionné depuis le fichier `.msix` ne suit pas l’`.appinstaller` : redéployez chaque version, ou lancez `Add-AppxPackage -AppInstallerFile …` par utilisateur (script d’ouverture de session) pour activer la mise à jour automatique.

Intune : le profil « Certificat approuvé » ne propose pas le magasin TrustedPeople (seulement Root/Intermediate) ; importer `RadexPaieRH.cer` par un script de plateforme PowerShell exécuté en contexte système (`certutil -addstore TrustedPeople RadexPaieRH.cer`), puis publier `RadexPaieRH-Windows-x64.msix` comme application métier (*Application métier Windows* / LOB), contexte appareil ou utilisateur. Variante avec mises à jour automatiques : script PowerShell de plateforme exécutant `Add-AppxPackage -AppInstallerFile …` dans le contexte utilisateur. Le premier démarrage demande une fois l’élévation UAC pour enregistrer le service `RadexPaieRHDB`.

**2b. Installateur .exe (NSIS, par utilisateur, sans droits administrateur)** :

```bat
:: cmd.exe — installation par défaut dans %LOCALAPPDATA%\Programs\RadexPaieRH
RadexPaieRH-Windows-x64-Setup.exe /S
RadexPaieRH-Windows-x64-Setup.exe /S /D=C:\Users\Public\RadexPaieRH
:: /D= toujours en dernier, sans guillemets ; le dossier doit rester modifiable par l'utilisateur (mises à jour)
"%LOCALAPPDATA%\Programs\RadexPaieRH\uninstall.exe" /S
```

Mises à jour : updater intégré (correctifs signés, remplacement au redémarrage, retour arrière). Pour les installer sans invite sur tout le parc :

```powershell
reg add HKLM\Software\Policies\RadexPaieRH /v SilentUpdates /t REG_DWORD /d 1 /f
```

N’installez pas les deux variantes sur un même poste : elles partagent les mêmes données.

**Publication** : job `downloads` de `release.yml` (bucket R2 `paiemaroc-updates`, préfixe `paie-rh/` ; copies versionnées en premier, `latest/` ensuite, `.appinstaller` en dernier). Le MSIX est construit et signé sous Windows avec `MSIX_CERT_PFX_B64` / `MSIX_CERT_PASSWORD` (sans eux : ignoré) ; l’éditeur (`Publisher`) est lu dans le certificat. Essai sans publication : `gh workflow run release.yml --ref <branche> -f dry_run=true` (artefacts `windows-msix` et `paie-rh-downloads`).
