---
title: Politique de confidentialité
description: Données traitées par Radex Paie & RH (mises à jour, relais, diagnostics facultatifs) et ce site : finalités, durées de conservation et vos droits (loi 09-08, RGPD).
path: /confidentialite/
---

*Dernière mise à jour : {{lastUpdated}}*

Cette politique explique quelles données personnelles sont traitées lorsque vous utilisez l’application **Radex Paie & RH**, ses services en ligne (vérification des mises à jour, téléchargements, relais de synchronisation multi-sites) et le site **paie.radex.ma**. Elle respecte la loi marocaine n° 09-08 relative à la protection des personnes physiques à l’égard du traitement des données à caractère personnel et s’inspire des principes du Règlement général sur la protection des données (RGPD) de l’Union européenne.

## En bref

- **Vos données de paie restent sur vos postes.** L’application les enregistre dans une base PostgreSQL locale. Radex n’y a pas accès ; si vous activez la synchronisation, seules des copies chiffrées de bout en bout, illisibles pour Radex, transitent par le relais.
- **Diagnostics facultatifs, désactivés par défaut.** Rapports de plantage et statistiques d’utilisation anonymes ne sont envoyés que si un administrateur les active ; ils ne contiennent ni donnée de paie ni donnée personnelle, aucun texte libre (seulement des types d’erreur techniques et des emplacements dans le code), et peuvent être désactivés à tout moment.
- **Synchronisation et sauvegardes distantes : optionnelles et chiffrées de bout en bout.** Le relais ne voit que des métadonnées techniques.
- **Mises à jour :** l’application lit un fichier public en indiquant uniquement son numéro de version.
- **Ce site** ne dépose aucun cookie et n’utilise aucun outil de mesure d’audience.

## 1. Responsable du traitement {#responsable}

{{companyName|Radex}}{{#if legalForm}}, {{legalForm}}{{/if}}{{#if capital}} au capital de {{capital}}{{/if}}, dont le siège est situé {{address}}{{#if rc}}, immatriculée au registre du commerce sous le n° {{rc}}{{/if}}{{#if ice}}, ICE {{ice}}{{/if}} (« **Radex** », « nous »).

Contact pour toute question relative à vos données : [karim@radex.ma](mailto:karim@radex.ma).

{{#if cndp}}Déclaration / autorisation auprès de la Commission nationale de contrôle de la protection des données à caractère personnel (CNDP) : {{cndp}}.{{/if}}

## 2. Données traitées par l’application {#application}

### 2.1 Données de paie et RH (stockées localement)

L’application traite les données que vous y saisissez ou importez : identité des salariés, CIN, numéro CNSS, situation familiale, contrat, salaires et éléments de paie, RIB, absences, congés, pointages, documents RH, ainsi que les comptes utilisateurs de l’application (identifiant, rôle, mot de passe haché avec Argon2id).

Ces données sont enregistrées **uniquement sur vos ordinateurs**, dans une base PostgreSQL embarquée accessible depuis le poste seulement, et dans le dossier de données de l’application (`%APPDATA%\RadexPaieRH` et `%ProgramData%\RadexPaieRH` sous Windows, `~/Library/Application Support/RadexPaieRH` sous macOS, `~/.config/RadexPaieRH` sous Linux). Elles ne sont jamais transmises à Radex sous une forme lisible : seule la synchronisation optionnelle (§ 2.3) en fait circuler des copies chiffrées de bout en bout.

Pour ces données, **votre entreprise est le responsable du traitement** à l’égard de ses salariés : il lui appartient notamment d’effectuer les formalités auprès de la CNDP, d’informer ses salariés et de sécuriser ses postes. Radex n’agit pas comme sous-traitant pour un usage local de l’application.

Les pointeuses ZKTeco sont lues en lecture seule ; l’application conserve les identifiants de liaison et les événements de pointage, **jamais les gabarits de visage ou d’empreinte**.

### 2.2 Vérification et téléchargement des mises à jour

Au démarrage puis toutes les 6 heures, l’application (hors paquet MSIX, où Windows s’en charge) télécharge un manifeste public signé depuis `paie-updates.radex.ma` ; sous Windows (.exe) et macOS, elle télécharge ensuite le paquet de la nouvelle version, sous Linux elle se contente de vous la signaler. La requête ne contient **aucune donnée personnelle ni identifiant** : seulement un en-tête `User-Agent: RadexPaieRH/<version>`. Comme pour tout accès Internet, le serveur reçoit techniquement votre adresse IP ; elle n’est pas utilisée pour vous identifier.

Les fichiers d’installation sont téléchargés depuis `paie-dl.radex.ma`. Les installations MSIX consultent le fichier `.appinstaller` à cet emplacement pour les mises à jour Windows.

### 2.3 Synchronisation multi-sites (optionnelle) {#synchronisation}

Si vous activez la synchronisation, vos postes échangent leurs modifications par un relais (`paie-relay.radex.ma` ou un relais que vous hébergez). Les modifications et les sauvegardes sont **chiffrées de bout en bout** (AES-256-GCM ; clés protégées par X25519 + ML-KEM-768) et signées (Ed25519) : le relais **ne peut pas lire** les salaires, CIN, RIB, pointages ni aucun contenu.

Le relais traite et conserve les **métadonnées** nécessaires à son fonctionnement :

- identifiants de groupe (« salle ») et de membres, clés publiques, libellés de postes, rôles et listes de sites ;
- tailles et horodatages des modifications et des sauvegardes, portée des modifications, empreintes des jetons d’invitation ;
- les modifications et sauvegardes elles-mêmes, sous forme **chiffrée** ;
- les adresses IP de connexion, utilisées le temps de la requête et, pour limiter les abus, comptabilisées uniquement sous forme de **hachage salé** (l’adresse brute n’est pas enregistrée).

**Finalité :** fournir le service de synchronisation et de sauvegarde, et le protéger contre les abus. **Base :** l’exécution du service demandé (contrat) et notre intérêt légitime à sécuriser le service.

**Conservation :** les données d’un groupe sont conservées tant que le groupe est actif. Les sauvegardes automatiques sont limitées aux 7 plus récentes ; les sauvegardes manuelles sont conservées jusqu’à leur suppression par le propriétaire ou un administrateur du groupe. Sur demande du propriétaire du groupe{{#if relayRetention}}, ou après {{relayRetention}} d’inactivité{{/if}}, le groupe et ses données chiffrées sont supprimés. Les compteurs anti-abus hachés sont purgés au fil de l’eau, dès que leur fenêtre (une heure ou un jour) est dépassée.

### 2.4 Rapports de plantage et statistiques d’utilisation (facultatifs) {#diagnostics}

Ces deux envois sont **désactivés par défaut**. Ils ne sont activés que si un administrateur de l’installation coche « Envoyer les rapports de plantage » et/ou « Statistiques d’utilisation anonymes » (premier lancement ou Paramètres › Confidentialité) ; le choix vaut pour tous les utilisateurs du poste et se modifie à tout moment. Votre service informatique peut les interdire par stratégie (`HKLM\Software\Policies\RadexPaieRH`, valeur `TelemetryDisabled` = 1) ou par la variable d’environnement `RADEXPAIERH_TELEMETRY=0`.

**Rapports de plantage** (en cas d’erreur interne, d’arrêt inattendu, d’échec du démarrage de la base de données ou d’une mise à jour) : version de l’application, système d’exploitation, architecture et version du système, type d’installation (.exe, MSIX, DMG, .deb), date de l’incident, type technique de l’erreur et emplacements dans le code (fichier, fonction, numéro de ligne), plus, le cas échéant, un code technique généré par l’application (par exemple `PG_INITDB_FAILED`, une classe d’erreur comme « index out of range » ou un code SQLSTATE de PostgreSQL). **Aucun texte libre n’est envoyé** : tout autre texte du message d’erreur, qui pourrait contenir une saisie (un nom, un identifiant…), est remplacé par « [texte retiré] » avant l’envoi, et le service le retire une seconde fois s’il en reçoit.

**Statistiques d’utilisation anonymes** (une fois par jour) : nombre d’utilisations des pages et fonctions, nombre de démarrages, durées techniques agrégées (médiane et 95ᵉ centile du démarrage, de l’ouverture de la base, du calcul de paie, de la génération des PDF et des exports), et tailles par tranches (nombre de salariés, de sites et d’utilisateurs : 1–9, 10–49, 50–199, 200–999, 1000 et plus).

Chaque envoi porte un **identifiant d’installation aléatoire**, sans lien avec votre société ni vos utilisateurs, que vous pouvez réinitialiser (« Réinitialiser l’identifiant »). Ne sont **jamais** envoyés : le nom de la société, les données des salariés (noms, CIN, CNSS, RIB, salaires, montants), les e-mails, les noms d’utilisateur ou d’ordinateur, les chemins de fichiers personnels, ni les paramètres ou le détail des requêtes SQL. Le texte des messages d’erreur n’étant jamais envoyé, aucun de ces éléments ne peut s’y trouver.

Même sans accord, l’application conserve sur le poste un journal des 20 derniers incidents (Paramètres › Diagnostic), nettoyé, qui peut garder le message d’erreur détaillé : ce détail ne quitte pas le poste. Vous pouvez copier un rapport ou, sur votre demande expresse et après affichage exact du contenu, l’envoyer au support ; la même règle s’applique alors (aucun texte libre, « [texte retiré] »).

**Destinataire :** le service `paie-telemetry.radex.ma`, exploité par Radex sur Cloudflare (Workers, Analytics Engine, D1, R2). L’adresse IP sert uniquement, sous forme de hachage salé, à limiter les abus ; elle n’est pas conservée.

**Finalité :** détecter et corriger les erreurs, mesurer la stabilité et les performances, et savoir quelles fonctions améliorer. **Base :** votre consentement, retirable à tout moment.

**Conservation :** rapports de plantage **90 jours** ; statistiques agrégées **12 mois**. La désactivation vide immédiatement la file d’attente locale des envois non encore transmis.

### 2.5 Préférences locales

La préférence d’installation silencieuse des mises à jour et les réglages d’affichage sont enregistrés sur le poste et ne sont pas transmis.

## 3. Données traitées par ce site {#site}

### 3.1 Navigation

Le site est servi par Cloudflare. Pour délivrer les pages et protéger le service (par exemple contre les attaques par déni de service), Cloudflare traite des données techniques : adresse IP, navigateur, page demandée, date et heure. Nous n’utilisons ces journaux qu’à des fins de sécurité et de diagnostic.

**Aucun cookie** n’est déposé et **aucun outil de mesure d’audience ou de publicité** n’est utilisé. Votre choix de thème (clair / sombre) est mémorisé dans le stockage local de votre navigateur (`localStorage`) ; il ne quitte pas votre appareil.

### 3.2 Formulaire de contact {#contact}

Lorsque vous nous écrivez, nous traitons votre nom, votre adresse e-mail, le nom de votre société (facultatif), l’objet et le contenu de votre message, ainsi que le pays de connexion indiqué par Cloudflare.

- **Finalité :** répondre à votre demande et, le cas échéant, assurer le suivi commercial ou le support. **Base :** votre consentement et les mesures précontractuelles prises à votre demande.
- **Acheminement :** le message est transmis par e-mail à l’équipe Radex via Cloudflare Email Routing ; il **n’est pas stocké** sur le site.
- **Protection anti-robot :** le formulaire utilise Cloudflare Turnstile, qui analyse des signaux techniques du navigateur pour distinguer un humain d’un robot, sans cookie publicitaire. Votre adresse IP est utilisée, de façon transitoire, pour limiter le nombre d’envois.
- **Conservation :** les échanges sont conservés {{#if contactRetention}}{{contactRetention}} à compter du dernier contact{{else}}pendant la durée nécessaire au traitement de votre demande et au suivi de la relation qui en découle{{/if}}, puis supprimés, sauf relation contractuelle en cours ou obligation légale de conservation.

## 4. Destinataires et sous-traitants {#destinataires}

Vos données ne sont **jamais vendues ni louées**. Elles ne sont accessibles qu’à l’équipe Radex habilitée et à nos sous-traitants techniques :

| Sous-traitant | Service | Données |
|---|---|---|
| Cloudflare, Inc. (États-Unis) | Hébergement du site, du relais (Workers, Durable Objects, D1, R2), des téléchargements et des mises à jour, du service de diagnostics facultatifs (Workers, Analytics Engine, D1, R2) ; acheminement des e-mails ; Turnstile | Journaux techniques, métadonnées du relais, données chiffrées, rapports de plantage et statistiques anonymes (si activés), messages du formulaire |
{{#if mailProvider}}| {{mailProvider}} | Messagerie de karim@radex.ma | Messages du formulaire et correspondance |{{/if}}

## 5. Transferts hors du Maroc {#transferts}

Cloudflare exploite un réseau mondial ; certaines données (journaux techniques, métadonnées et données chiffrées du relais, rapports de plantage et statistiques anonymes si vous les activez, messages de contact) peuvent être traitées hors du Maroc, notamment aux États-Unis et dans l’Union européenne. Ces transferts sont encadrés conformément aux articles 43 et 44 de la loi 09-08{{#if cndpTransfer}} ({{cndpTransfer}}){{/if}} et, pour les personnes situées dans l’Union européenne, par les clauses contractuelles types de la Commission européenne souscrites par Cloudflare.

Les données de paie, elles, ne quittent pas vos postes ; lorsqu’elles transitent par le relais, elles sont chiffrées et illisibles pour Radex comme pour Cloudflare.

## 6. Sécurité {#securite}

Nous appliquons des mesures adaptées : chiffrement de bout en bout de la synchronisation, signatures des mises à jour, HTTPS obligatoire, en-têtes de sécurité stricts, accès restreints aux outils d’exploitation, secrets hors du code source. Voir la page [Sécurité](/securite/).

## 7. Vos droits {#droits}

Conformément à la loi 09-08 (articles 7 à 9), vous disposez d’un droit d’**accès**, de **rectification** et d’**opposition**, pour motif légitime, au traitement de vos données, ainsi que du droit de vous opposer à toute prospection. Si le RGPD vous est applicable, vous disposez en outre des droits d’**effacement**, de **limitation**, de **portabilité** et du droit de **retirer votre consentement** à tout moment.

Vous pouvez retirer à tout moment votre accord aux rapports de plantage et aux statistiques d’utilisation en décochant les cases correspondantes dans Paramètres › Confidentialité : plus rien n’est envoyé et la file d’attente locale est vidée. Les données déjà reçues sont supprimées à l’échéance de leur durée de conservation ; l’identifiant d’installation étant aléatoire, indiquez-le (Paramètres › Confidentialité) si vous souhaitez leur suppression anticipée.

Pour exercer vos droits, écrivez à [karim@radex.ma](mailto:karim@radex.ma) en précisant votre demande ; nous pourrons vous demander de justifier de votre identité. Nous répondons dans un délai d’un mois au plus.

Si vous êtes salarié d’une entreprise utilisatrice et que votre demande concerne vos données de paie, adressez-vous à votre employeur : ces données sont sur ses postes et Radex n’y a pas accès.

Vous pouvez introduire une réclamation auprès de la **CNDP** ([www.cndp.ma](https://www.cndp.ma)) ou, dans l’Union européenne, auprès de l’autorité de protection des données de votre pays.

## 8. Mineurs {#mineurs}

L’application et ce site s’adressent aux professionnels. Ils ne sont pas destinés aux enfants et nous ne collectons pas sciemment de données les concernant.

## 9. Modifications {#modifications}

Nous pouvons mettre à jour cette politique, notamment lors de l’ajout d’une fonctionnalité. La date de dernière mise à jour figure en tête de page ; en cas de changement important, nous l’indiquerons dans les [nouveautés](/changelog/) de l’application.

## 10. Contact {#contact-dpo}

{{companyName|Radex}} — {{address}} — {{phone}} — [karim@radex.ma](mailto:karim@radex.ma)
