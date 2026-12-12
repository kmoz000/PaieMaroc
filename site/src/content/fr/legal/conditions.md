---
title: Contrat de licence et conditions d’utilisation
description: Contrat de licence utilisateur final (CLUF) du logiciel propriétaire Radex Paie & RH, conditions d’utilisation du site et des services en ligne (mises à jour, relais de synchronisation, sauvegardes), responsabilités.
path: /conditions/
---

*Dernière mise à jour : {{lastUpdated}}*

Le présent contrat (le « Contrat ») régit l’utilisation du logiciel **Radex Paie & RH** (le « Logiciel »), de ses services en ligne — vérification et téléchargement des mises à jour, relais de synchronisation et sauvegardes chiffrées (les « Services ») — et du site **paie.radex.ma** (le « Site »), édités par {{#if companyName}}{{companyName}} (« Radex »){{else}}Radex{{/if}}. Le « Client » désigne la personne physique ou morale qui installe ou utilise le Logiciel, ainsi que l’organisation pour le compte de laquelle il agit.

Installer, copier ou utiliser le Logiciel, ou cliquer sur « J’accepte » dans l’installateur, vaut acceptation du Contrat. Si vous n’acceptez pas le Contrat, n’installez pas le Logiciel et supprimez-le.

## 1. Objet et concession de licence {#licence}

Le Logiciel est un **logiciel propriétaire**. Il n’est pas distribué sous une licence libre ou open source.

Sous réserve du respect du Contrat, Radex concède au Client une **licence d’utilisation non exclusive, non cessible et non transférable** du Logiciel, sous forme de code objet, pour les besoins internes de son organisation{{#if licenceScope}}, dans le périmètre suivant : {{licenceScope}}{{/if}}. La licence est concédée pour la durée de protection du Logiciel par le droit d’auteur, sauf résiliation dans les conditions de l’article 11.

Le Client peut installer le Logiciel sur les postes de son organisation{{#if licenceScope}} dans ce périmètre{{/if}} et en réaliser une copie de sauvegarde. Les installateurs officiels sont publiés sur [paie.radex.ma/telecharger](/telecharger/) et sur le Microsoft Store.

Lorsque le Logiciel est obtenu par le Microsoft Store, le Contrat constitue le contrat de licence fourni par l’éditeur.

## 2. Restrictions {#restrictions}

Sauf autorisation écrite préalable de Radex, et sous réserve des exceptions expressément prévues par la législation applicable sur le droit d’auteur (notamment en matière d’interopérabilité, dans les limites et conditions fixées par la loi), le Client s’interdit de :

- décompiler, désassembler, procéder à l’ingénierie inverse du Logiciel ou tenter d’en reconstituer le code source ;
- modifier, adapter, traduire le Logiciel ou créer des œuvres dérivées ;
- reproduire le Logiciel au-delà de ce qui est nécessaire à son utilisation conforme et à la copie de sauvegarde ;
- distribuer, publier, sous-licencier, céder, louer, prêter ou mettre le Logiciel à disposition de tiers, y compris sous forme de service hébergé pour le compte de tiers ;
- contourner les mécanismes de vérification des mises à jour, de signature ou de contrôle d’accès ;
- supprimer ou modifier les mentions de propriété, de droit d’auteur ou de marque.

## 3. Propriété intellectuelle {#propriete}

Le Logiciel, son code source et objet, sa documentation, ses interfaces, ainsi que les noms **Radex** et **Radex Paie & RH** et les logos associés, sont et demeurent la propriété exclusive de Radex et sont protégés par la législation marocaine relative aux droits d’auteur et droits voisins, le droit des marques et les conventions internationales. Le Contrat ne transfère au Client aucun droit de propriété ; tout droit non expressément concédé est réservé.

## 4. Composants tiers {#composants-tiers}

Le Logiciel intègre des composants open source (notamment PostgreSQL, Wails, React, TipTap, pdf.js). Chacun reste soumis à sa propre licence, dont la liste figure sur la page [licences tierces](/licences-tiers/). Le Contrat ne restreint aucun des droits que ces licences accordent sur ces composants.

## 5. Données du Client {#donnees-client}

Les données saisies, importées ou produites par le Client avec le Logiciel (salariés, paie, déclarations, documents) **restent la propriété exclusive du Client**. Elles sont conservées sur ses postes ; Radex n’y a pas accès. Lorsque le Client utilise le relais ou les sauvegardes, les données sont chiffrées de bout en bout avant l’envoi et restent illisibles pour Radex. Le Client peut à tout moment exporter ses données dans les formats proposés par le Logiciel.

Le Client est responsable du traitement des données personnelles de ses salariés au sens de la loi 09-08 ; voir aussi la [politique de confidentialité](/confidentialite/).

## 6. Usage professionnel et responsabilité du Client {#responsabilite-utilisateur}

Le Logiciel est un **outil d’aide** à la préparation de la paie, des déclarations et des virements. Le Client reste seul responsable :

- de l’exactitude des données saisies ou importées et du paramétrage (société, rubriques, taux particuliers, conventions) ;
- de la vérification des bulletins, déclarations CNSS, fichiers bancaires et écritures comptables **avant tout envoi** ; il lui est recommandé de faire valider le premier fichier par sa banque et la première déclaration par la CNSS ;
- du respect de ses obligations légales d’employeur, notamment de déclaration auprès de la CNDP, d’information des salariés et de conservation des documents de paie ;
- de la sécurité de ses postes et de la **sauvegarde régulière** de ses données.

## 7. Mises à jour {#mises-a-jour}

Radex peut publier des mises à jour correctives, réglementaires ou fonctionnelles. Le Logiciel vérifie leur disponibilité et peut les télécharger et les installer automatiquement ; elles sont signées et l’application refuse tout paquet non authentique. Les mises à jour sont soumises au Contrat.

Les règles légales intégrées (barèmes, taux, plafonds) reflètent la réglementation connue à la date de chaque version. Il appartient au Client d’installer les mises à jour ; Radex n’est pas tenue de maintenir les versions antérieures.

## 8. Services en ligne {#services}

**Mises à jour et téléchargements.** Fournis sans garantie de disponibilité.

**Relais de synchronisation et sauvegardes chiffrées.** Le relais exploité par Radex est fourni selon les conditions de l’offre convenue avec Radex ([nous contacter](/contact/)) ; les sauvegardes chiffrées sont une offre premium activée par Radex pour un groupe. Les contenus étant chiffrés de bout en bout, **Radex ne peut ni les lire, ni les récupérer si vous perdez toutes les clés de votre groupe** (c’est-à-dire tous les postes membres). Le Client peut aussi utiliser un relais qu’il héberge lui-même ; il en assure alors seul l’exploitation, et les éléments nécessaires sont fournis par Radex sur demande, dans le cadre du Contrat.

Radex peut suspendre l’accès d’un groupe en cas d’usage abusif (surcharge, tentative d’intrusion, contenu illicite) ou de non-paiement d’une offre payante, après notification lorsque c’est possible.

## 9. Garantie limitée {#garantie}

{{#if warrantyPeriod}}Radex garantit, pendant {{warrantyPeriod}} à compter de la première installation d’une version, que le Logiciel fonctionne pour l’essentiel conformément à sa documentation.{{else}}Radex garantit, dans les conditions et limites de la garantie légale prévue par le Dahir formant Code des obligations et contrats, que le Logiciel fonctionne pour l’essentiel conformément à sa documentation.{{/if}} Au titre de cette garantie, la seule obligation de Radex est, à son choix, de corriger l’anomalie reproductible signalée ou de fournir une version corrigée.

Hors cette garantie et dans toute la mesure permise par la loi applicable, le Logiciel est fourni « en l’état » : Radex ne garantit pas qu’il sera exempt d’erreurs ou fonctionnera sans interruption, ni qu’il répondra à un besoin particulier du Client. Cette garantie ne couvre pas les anomalies résultant d’une modification, d’un paramétrage erroné, de données inexactes ou d’un usage non conforme.

## 10. Limitation de responsabilité {#limitation}

Dans toute la mesure permise par la loi applicable, et sous réserve des dispositions d’ordre public du Dahir formant Code des obligations et contrats :

- Radex ne saurait être tenue responsable des dommages indirects (perte de données, de chiffre d’affaires, pénalités ou majorations de retard, préjudice commercial) résultant de l’utilisation du Logiciel ou des Services ;
- pour les Services payants, la responsabilité totale de Radex est limitée aux sommes effectivement payées pour le Service concerné au cours des douze mois précédant le fait générateur.

Aucune limitation ne s’applique en cas de faute lourde ou de dol.

## 11. Durée et résiliation {#resiliation}

Le Contrat prend effet à la première installation ou utilisation du Logiciel. Le Client peut y mettre fin à tout moment en désinstallant le Logiciel. Radex peut le résilier de plein droit en cas de manquement du Client à ses articles 1 à 3, non réparé dans les trente jours suivant une mise en demeure (sans délai si le manquement n’est pas réparable).

À la résiliation, le Client cesse d’utiliser le Logiciel et le désinstalle. Il conserve ses données et peut les exporter avant la désinstallation ; les articles 3, 5, 10 et 13 survivent à la résiliation.

## 12. Site {#site}

Le contenu du Site (textes, captures, graphismes) est protégé par le droit d’auteur. Les captures d’écran ont été réalisées avec des **données de démonstration fictives**. Les informations du Site sont fournies à titre indicatif et ne constituent pas un conseil juridique, fiscal ou social. Voir aussi la [politique de confidentialité](/confidentialite/).

## 13. Droit applicable et litiges {#droit}

Le Contrat est régi par le droit marocain. À défaut de règlement amiable dans un délai de trente jours, tout litige relatif à sa formation, son interprétation ou son exécution relève de la compétence {{#if court}}exclusive du {{court}}{{else}}des tribunaux du Royaume du Maroc territorialement compétents{{/if}}, sous réserve des règles impératives protégeant les consommateurs.

## 14. Modification du Contrat {#modification}

Radex peut modifier le Contrat. La version applicable est celle publiée sur le Site à la date d’utilisation ; pour les Services payants, toute modification substantielle est notifiée au Client au moins 30 jours à l’avance.

## 15. Contact {#contact}

{{companyName|Radex}} — {{address}} — {{phone}} — [karim@radex.ma](mailto:karim@radex.ma)

## English summary {#english}

*For information only; the French text prevails.* Radex Paie & RH is proprietary software, © 2026 Radex, all rights reserved. Radex grants a non-exclusive, non-transferable licence to use the object code for the customer’s internal needs within the licensed scope. Decompilation (except where mandatory law allows it), modification, redistribution, sublicensing, rental and lending are prohibited. Customer data remains the customer’s property. Open-source components keep their own licences ([list](/licences-tiers/)). Limited warranty and limitation of liability as stated above. Governed by Moroccan law; exclusive jurisdiction of the commercial court named above.
