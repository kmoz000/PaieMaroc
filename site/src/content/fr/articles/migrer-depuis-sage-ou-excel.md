---
title: Migrer sa paie depuis Sage Paie ou Excel : méthode et check-list
description: Migrer la paie depuis Sage Paie ou Excel vers Radex Paie & RH : export CSV, import contrôlé, mois en parallèle, premier BDS et comptabilité Sage conservée.
slug: migrer-depuis-sage-ou-excel
date: 2026-12-13
updated: 2026-12-13
author: Radex
category: Migration
readingMinutes: 7
---

Changer de logiciel de paie inquiète souvent davantage que le choix du logiciel lui-même : peur de perdre l’historique, de payer un salarié en double ou de rater une déclaration CNSS. Une migration bien préparée se déroule pourtant sans rupture, à condition de suivre une méthode : extraire des données propres, les importer avec contrôle, comparer un mois complet en parallèle, puis valider les premiers fichiers officiels. Cet article décrit cette méthode pour une paie tenue sous Sage Paie ou sous Excel.

Sage et Sage 100 sont des marques de The Sage Group plc ; Radex n’est pas affilié à Sage.

> Cet article est informatif. Pour les points de clôture comptable et fiscale, faites-vous accompagner par votre expert-comptable.

## Choisir le bon moment {#bon-moment}

Le moment le plus simple pour migrer est le **début d’un mois**, après la clôture de la paie précédente et le dépôt de la déclaration CNSS correspondante. Le début d’année civile facilite en outre le suivi des cumuls annuels de l’IR. Évitez de démarrer pendant une période chargée (clôture annuelle, vague d’embauches, contrôle en cours).

## Étape 1 : préparer et exporter les données {#exporter}

Exportez la liste du personnel au format CSV, depuis Sage Paie ou depuis la feuille Excel qui sert de référence. Dans les deux cas, rassemblez au minimum :

| Donnée | Pourquoi elle compte |
|---|---|
| Matricule, nom, prénom, CIN | Identification du salarié |
| Numéro d’immatriculation CNSS | Déclaration e-BDS ; la clé est contrôlée à l’import |
| Date d’embauche (et d’ancienneté si différente) | Prime d’ancienneté, congés, indemnités de sortie |
| Salaire de base, fonction, catégorie | Calcul du bulletin |
| Situation familiale, personnes à charge | Réduction d’IR pour charges de famille |
| Affiliation CIMR, taux, mutuelle | Retenues et charges patronales |
| Mode de paiement et RIB (24 chiffres) | Fichier de virement |
| Soldes de congés à la date de bascule | Continuité des droits |

Profitez de l’extraction pour nettoyer : doublons, salariés sortis encore actifs, RIB incomplets, numéros CNSS approximatifs.

## Étape 2 : importer et contrôler {#importer}

Radex Paie & RH importe les salariés et les éléments variables par fichier CSV, par lots de 5 000 lignes. Chaque ligne est contrôlée ; un numéro d’immatriculation CNSS dont la clé est incorrecte est rejeté, avec la ligne concernée, ce qui permet de corriger la source plutôt que de découvrir l’erreur au moment du dépôt sur Damancom.

Après l’import, vérifiez par sondage plusieurs fiches complètes, et contrôlez au moins :

- le nombre de salariés actifs, comparé à l’ancien système ;
- la masse salariale de base totale ;
- le nombre de personnes à charge déclarées ;
- les salariés affiliés à la CIMR.

## Étape 3 : faire un mois en parallèle {#mois-parallele}

L’étape décisive est le **mois en parallèle** : la paie du mois est calculée dans l’ancien système et dans Radex Paie & RH, puis les résultats sont comparés salarié par salarié.

| Contrôle | Écart attendu |
|---|---|
| Brut imposable | Nul, sauf élément mal repris |
| CNSS et AMO salariales | Nul |
| Net imposable | Nul, sauf différence de frais professionnels |
| IR | Nul ou expliqué (barème, charges de famille, arrondis) |
| Net à payer | Nul ou expliqué |
| Charges patronales | Nul ou expliqué |

Un écart n’est pas forcément une erreur du nouveau logiciel : une feuille Excel peut, par exemple, appliquer encore 500 MAD par personne à charge au lieu des 600 MAD prévus à partir de 2026, ou l’ancien taux de frais professionnels. Chaque écart doit être compris et documenté avant la bascule. Les règles de calcul sont détaillées dans l’article sur le [calcul de l’IR 2026](/articles/calcul-ir-2026-bareme-maroc/) et celui sur les [cotisations CNSS et AMO](/articles/cotisations-cnss-amo-plafonds-2026/).

## Étape 4 : valider les fichiers officiels {#fichiers-officiels}

Lors du premier mois réel :

1. **Déclaration CNSS** : importez le préétabli du mois, générez le fichier BDS et vérifiez le résultat du dépôt sur Damancom. Voir [la déclaration e-BDS](/articles/declaration-cnss-e-bds-damancom/).
2. **Virements** : produisez un fichier de test et faites-le valider par votre banque avant le premier paiement réel. Voir [les virements de salaires](/articles/virements-salaires-simt-iso-20022/).
3. **Comptabilité** : générez l’écriture de paie et faites-la contrôler par le comptable.

## Garder Sage 100 Comptabilité i7 {#garder-sage-comptabilite}

Changer de logiciel de paie n’impose pas de changer de logiciel comptable. Radex Paie & RH exporte l’écriture de paie (OD de paie) au format d’import de Sage 100 Comptabilité i7, en utilisant le plan comptable de l’entreprise. Paramétrez une fois la correspondance entre les rubriques de paie et vos comptes (salaires, CNSS, AMO, IR, CIMR, net à payer), puis vérifiez la première écriture importée avec votre comptable.

## Check-list de migration {#check-list}

- Date de bascule fixée au début d’un mois, après clôture et déclaration du mois précédent.
- Liste du personnel exportée en CSV et nettoyée.
- Import réalisé, rejets (notamment clés CNSS) corrigés à la source.
- Soldes de congés et dates d’ancienneté repris et vérifiés.
- Mois en parallèle réalisé, écarts expliqués et documentés.
- Premier fichier BDS déposé et contrôlé sur Damancom.
- Fichier de virement validé par la banque.
- Écriture OD de paie importée et contrôlée en comptabilité.
- Ancien système conservé en lecture pour l’historique.

## En pratique avec Radex Paie & RH {#en-pratique}

Radex Paie & RH est gratuit et s’installe sur le poste de l’entreprise : vous pouvez réaliser le mois en parallèle sans engagement. Consultez la page [alternative à Sage 100 Paie](/alternative-sage-100-paie/), les [fonctionnalités](/fonctionnalites/), la [sécurité des données](/securite/) et la [FAQ](/faq/), puis [téléchargez le logiciel](/telecharger/). Pour préparer une migration, vous pouvez aussi nous [contacter](/contact/).

Articles liés : [heures supplémentaires](/articles/heures-supplementaires-maroc-25-50-100/), [prime d’ancienneté](/articles/prime-anciennete-article-350/) et [solde de tout compte](/articles/solde-de-tout-compte-maroc/).

## Sources {#sources}

- Code général des impôts 2026 — DGI : https://www.finances.gov.ma/Publication/dgi/2025/CGI-2026-FR.pdf
- Portail Damancom de la CNSS : https://www.damancom.ma
- Paramètres MA-2026.2 de Radex Paie & RH.
