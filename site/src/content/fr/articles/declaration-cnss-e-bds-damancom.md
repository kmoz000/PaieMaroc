---
title: Déclaration CNSS e-BDS sur Damancom : du préétabli au fichier BDS
description: Produire le fichier e-BDS de la CNSS à partir du préétabli Damancom : structure A00–A03 et B00–B06, nouveaux salariés, erreurs bloquantes et check-list.
slug: declaration-cnss-e-bds-damancom
date: 2026-12-13
updated: 2026-12-13
author: Radex
category: Déclarations
readingMinutes: 7
---

Chaque mois, l’employeur déclare à la CNSS les salaires versés et les jours travaillés de ses salariés. Sur le portail Damancom, cette déclaration peut être déposée sous forme de fichier : le bordereau de déclaration des salaires électronique, ou e-BDS. Le format est strict, et une seule ligne non conforme suffit à faire rejeter le dépôt. Cet article explique le cycle préétabli → BDS, la structure du fichier et les contrôles qui évitent la plupart des rejets.

> Cet article est informatif. Les spécifications de référence sont celles publiées par la CNSS ; en cas de doute, rapprochez-vous de la CNSS ou de votre expert-comptable.

## Le cycle mensuel {#cycle-mensuel}

1. **Télécharger le préétabli** du mois sur Damancom. Ce fichier, préparé par la CNSS, contient l’identification de l’employeur et la liste des salariés connus pour la période.
2. **Calculer la paie** du mois (salaires, jours déclarés, situations particulières).
3. **Générer le fichier BDS** en réponse au préétabli : chaque salarié du préétabli doit y figurer, avec ses salaires et ses jours, et les nouveaux salariés y sont ajoutés.
4. **Déposer le fichier** sur Damancom et contrôler le résultat du traitement.
5. **Payer** les cotisations selon les modalités du portail.

## La structure du fichier {#structure}

Le préétabli et le BDS sont des fichiers texte à enregistrements de longueur fixe. Dans Radex Paie & RH, chaque enregistrement fait **exactement 260 caractères ASCII** et se termine par un saut de ligne (LF).

| Fichier | Enregistrements | Rôle |
|---|---|---|
| Préétabli (fourni par la CNSS) | A00 à A03 | En-têtes, identification de l’employeur, une ligne A02 par salarié connu, totaux |
| BDS (produit par l’employeur) | B00 à B06 | En-têtes, une ligne B02 par salarié du préétabli, lignes B04 pour les nouveaux salariés, récapitulatifs et totaux |

Trois règles structurent la correspondance entre les deux fichiers :

- **Chaque salarié A02 doit produire un B02.** Un salarié du préétabli absent du BDS bloque la génération : il faut le déclarer, éventuellement avec une situation particulière (sortie, maladie, etc.).
- **Les nouveaux salariés sont déclarés en B04.** Lorsqu’il n’y a aucun nouveau salarié, une ligne B04 vide reste obligatoire.
- **La période AAAAMM du préétabli doit correspondre au mois actif** de la paie. Utiliser le préétabli d’un autre mois est une cause classique de rejet.

## Nouveaux salariés et cas particuliers {#nouveaux-salaries}

| Cas | Numéro d’immatriculation | Exigences |
|---|---|---|
| Nouveau salarié immatriculé | Numéro CNSS du salarié | Clé de contrôle valide |
| Nouveau salarié non encore immatriculé | 000000000 | Nom complet et CIN valide obligatoires |
| Main-d’œuvre occasionnelle | 999999999 | Selon les règles CNSS applicables |

Radex Paie & RH prend en charge les codes de situation **SO, DE, IT, IL, AT, CS, MS et MP**. Ils permettent de déclarer un salarié présent dans le préétabli mais qui n’a pas, ou pas entièrement, travaillé dans le mois. Vérifiez la définition de chaque code dans la documentation CNSS avant de l’utiliser.

## Les contrôles avant dépôt {#controles}

Radex Paie & RH vérifie le fichier avant de le produire. Les contrôles portent sur :

- **l’ordre des enregistrements** (B00 à B06, dans la séquence attendue) ;
- **la longueur** de chaque ligne (260 caractères) et le jeu de caractères ASCII ;
- **les plafonds** : le salaire plafonné déclaré ne doit pas dépasser 6 000 MAD par salarié et par mois ;
- **les jours déclarés**, qui doivent rester dans les limites admises pour le mois ;
- **les identifiants** : numéro d’affiliation de l’employeur, numéros d’immatriculation et leurs clés, CIN pour les non-immatriculés ;
- **les totaux verticaux** (somme des lignes égale aux totaux du fichier) et **horizontaux** (cohérence interne de chaque ligne) ;
- **les sommes de contrôle** attendues dans les enregistrements récapitulatifs.

## Les erreurs bloquantes les plus fréquentes {#erreurs-bloquantes}

| Erreur | Cause habituelle | Correction |
|---|---|---|
| Salarié manquant | Salarié sorti non déclaré dans le BDS | Le déclarer avec la situation adaptée |
| Période incohérente | Préétabli d’un autre mois | Télécharger le préétabli du mois actif |
| Clé d’immatriculation invalide | Erreur de saisie du numéro CNSS | Corriger la fiche salarié |
| Non-immatriculé incomplet | Numéro 000000000 sans nom complet ou sans CIN valide | Compléter la fiche |
| B04 absent | Aucun nouveau salarié, ligne omise | Laisser la ligne B04 vide |
| Totaux faux | Modification manuelle du fichier | Régénérer le fichier, ne jamais l’éditer à la main |
| Longueur de ligne incorrecte | Fichier ouvert puis enregistré dans un tableur ou un éditeur | Déposer le fichier tel que généré |

## Check-list mensuelle {#check-list}

- Le préétabli téléchargé correspond au mois de paie actif.
- Tous les salariés du préétabli ont un bulletin ou une situation.
- Les nouveaux salariés ont un numéro CNSS valide, ou 000000000 avec nom complet et CIN.
- Les sorties du mois sont déclarées avec le bon code de situation.
- Le total des salaires déclarés est rapproché du journal de paie.
- Le fichier n’a pas été modifié après génération.
- Le résultat du dépôt sur Damancom a été vérifié et archivé.

## Le premier fichier : validez-le sur Damancom {#premier-fichier}

Lors du premier mois d’utilisation d’un nouveau logiciel, déposez le fichier sur Damancom et vérifiez attentivement le résultat du traitement avant de considérer le processus comme acquis. Les contrôles locaux réduisent fortement le risque de rejet, mais seule la plateforme de la CNSS fait foi.

## En pratique avec Radex Paie & RH {#en-pratique}

Dans Radex Paie & RH, vous importez le préétabli du mois ; le logiciel rapproche les salariés, signale les absents et les incohérences, puis génère le fichier BDS prêt à déposer. Voir les [fonctionnalités](/fonctionnalites/), la [sécurité des données](/securite/), la [FAQ](/faq/) et le [téléchargement](/telecharger/).

Articles liés : [cotisations CNSS, AMO et plafonds 2026](/articles/cotisations-cnss-amo-plafonds-2026/), [solde de tout compte](/articles/solde-de-tout-compte-maroc/) et [migrer depuis Sage ou Excel](/articles/migrer-depuis-sage-ou-excel/).

## Sources {#sources}

- Portail Damancom de la CNSS : https://www.damancom.ma
- Paramètres MA-2026.2 de Radex Paie & RH.
