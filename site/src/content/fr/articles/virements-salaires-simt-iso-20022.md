---
title: Virements de salaires au Maroc : CSV, SIMT 500 et ISO 20022
description: Virements de masse des salaires au Maroc : formats CSV, SIMT 500 et ISO 20022 pain.001, contrôle des RIB à 24 chiffres et validation du fichier avec la banque.
slug: virements-salaires-simt-iso-20022
date: 2026-12-13
updated: 2026-12-13
author: Radex
category: Banque
readingMinutes: 6
---

Une fois la paie validée, les salaires nets doivent être versés. Au-delà de quelques salariés, la saisie des virements un par un dans la banque en ligne devient longue et source d’erreurs. Les banques marocaines proposent des services de virement de masse qui acceptent un fichier unique contenant tous les ordres de paiement. Cet article présente les formats de fichiers produits par Radex Paie & RH, les contrôles à effectuer sur les RIB et la démarche de validation avec la banque.

> Cet article est informatif. Le format exact accepté dépend de votre contrat avec la banque : seule votre banque peut confirmer les spécifications à respecter.

## Pourquoi un fichier de virement {#pourquoi}

- **Fiabilité** : les montants viennent directement du journal de paie, sans ressaisie.
- **Traçabilité** : un fichier par mois, rapprochable du total des nets à payer.
- **Gain de temps** : un seul dépôt et une seule validation pour l’ensemble des salariés.
- **Séparation des rôles** : la personne qui prépare la paie n’est pas nécessairement celle qui signe l’ordre dans la banque en ligne.

## Les formats disponibles {#formats}

| Format | Caractéristiques | Usage |
|---|---|---|
| CSV | Encodage UTF-8 avec BOM, séparateur point-virgule, cellules protégées contre l’injection de formules de tableur | Contrôle interne, import dans certains portails bancaires |
| SIMT 500 | Enregistrements de longueur fixe de 500 caractères ; archive ZIP, découpée par tranches de 99 999 opérations | Format interbancaire marocain proposé par plusieurs banques |
| ISO 20022 pain.001.001.03 | Message XML standard d’initiation de virement | À confirmer avec la banque avant utilisation |

Les banques communiquent elles-mêmes sur plusieurs formats. Par exemple, la BMCI cite AMB160, SIMT500 et MT101 pour son service de virement de masse, et l’offre e-corpo de Crédit du Maroc cite SIMT, AMB160 et SICPA. Ces mentions illustrent la diversité des formats : elles ne garantissent pas qu’un format donné soit ouvert sur votre contrat.

### Le CSV et la protection contre l’injection de formules {#csv-injection}

Un fichier CSV ouvert dans un tableur peut interpréter comme une formule une cellule commençant par `=`, `+`, `-` ou `@`. Un nom de salarié ou un libellé mal intentionné pourrait alors déclencher un calcul ou un lien indésirable. Radex Paie & RH neutralise ces cellules à l’export. Le BOM UTF-8 permet par ailleurs aux tableurs d’afficher correctement les accents.

### Le découpage SIMT 500 {#decoupage-simt}

Le fichier SIMT est découpé à 99 999 opérations. Pour une entreprise de 150 000 bénéficiaires, l’archive ZIP contiendrait ainsi deux fichiers : 99 999 opérations dans le premier et 50 001 dans le second. Pour la grande majorité des entreprises, l’archive ne contient qu’un seul fichier.

## Contrôler les RIB {#controle-rib}

Le RIB marocain comporte **24 chiffres**, dont les **2 derniers constituent une clé de contrôle**. Avant de produire un fichier de virement, Radex Paie & RH vérifie :

- que le RIB de l’entreprise (compte débité) contient 24 chiffres et que sa clé est correcte ;
- que le RIB de chaque salarié payé par virement contient 24 chiffres et que sa clé est correcte.

Une clé incorrecte bloque la génération du fichier, avec le nom du salarié concerné : mieux vaut corriger la fiche que voir l’opération rejetée par la banque. La clé ne garantit cependant pas que le compte appartient bien au salarié : faites confirmer tout nouveau RIB ou toute modification par un justificatif bancaire.

## Exemple de rapprochement {#exemple-rapprochement}

Avant d’envoyer le fichier, rapprochez son total du journal de paie. Exemple pour trois salariés :

| Salarié | Net à payer (MAD) | Mode de paiement |
|---|---|---|
| Salarié A | 9 003,64 | Virement |
| Salarié B | 4 730,40 | Virement |
| Salarié C | 3 200,00 | Chèque |
| **Total des nets** | **16 934,04** | |
| **Total du fichier de virement** | **13 734,04** | A + B |

L’écart de 3 200,00 MAD correspond exactement au salarié payé par chèque : le rapprochement est cohérent. Tout autre écart doit être expliqué avant l’envoi.

## Valider avec la banque avant la production {#validation-banque}

1. **Demander la spécification** du format ouvert sur votre contrat (SIMT, ISO 20022, CSV ou autre).
2. **Produire un fichier de test** avec un petit nombre de salariés et des montants réels ou symboliques selon les consignes de la banque.
3. **Le faire valider** par le service de banque en ligne ou votre chargé de clientèle.
4. **Archiver la confirmation** de validation et noter le format retenu dans votre procédure de paie.
5. **Passer en production** uniquement après cette validation, puis contrôler les premiers relevés.

## Bonnes pratiques de sécurité {#securite}

- Ne transmettez pas les fichiers de virement par messagerie non sécurisée.
- Supprimez les copies temporaires après dépôt.
- Limitez l’accès aux fiches salariés contenant les RIB.
- Gardez une trace de qui a généré et qui a signé chaque fichier.

## En pratique avec Radex Paie & RH {#en-pratique}

Radex Paie & RH génère le fichier de virement (CSV, SIMT 500 ou ISO 20022) à partir des nets de la paie du mois et contrôle les RIB avant export. Voir les [fonctionnalités](/fonctionnalites/), les mesures de [sécurité](/securite/), la [FAQ](/faq/) et le [téléchargement](/telecharger/). Pour une question sur un format bancaire, [contactez-nous](/contact/).

Articles liés : [calcul de l’IR 2026](/articles/calcul-ir-2026-bareme-maroc/), [déclaration CNSS e-BDS](/articles/declaration-cnss-e-bds-damancom/) et [migrer depuis Sage ou Excel](/articles/migrer-depuis-sage-ou-excel/).

## Sources {#sources}

- BMCI, virement de masse : https://www.bmci.ma/entreprises/gestion-des-flux/optimiser-tresorerie/virement-de-masse/
- Paramètres MA-2026.2 de Radex Paie & RH.
