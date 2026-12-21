# Import de l'OD de paie dans Sage 100 Comptabilité i7

Radex Paie & RH génère une écriture d'opérations diverses (OD) de paie équilibrée, au plan comptable CGNC marocain,
sous forme de fichier texte délimité à importer avec un **format paramétrable** Sage.

## Fichier produit

- Nom : `SAGE100_I7_PAIE_AAAAMM.txt`
- Encodage : ANSI (Windows-1252) par défaut, UTF-8 en option (Paramètres société ▸ Comptabilité Sage).
- Séparateur : point-virgule `;`, fin de ligne CRLF, décimales à la virgule (option).
- En-tête : absent par défaut (option « Inclure l'en-tête »).
- Date d'écriture : dernier jour du mois de paie, format `JJMMAA`.
- Libellés limités à 35 caractères (champ *Libellé écriture* de Sage).

| # | Champ | Exemple | Champ Sage |
|---|-------|---------|------------|
| 1 | Journal | `OD` | Code journal |
| 2 | Date | `311026` | Date (JJMMAA) |
| 3 | Pièce | `PAIE202610` | N° pièce |
| 4 | Compte | `617100` | N° compte général |
| 5 | Tiers | *(vide)* | N° compte tiers |
| 6 | Section | `SITE-01` | Section analytique |
| 7 | Libellé | `Salaires bruts 10/26 SITE-01` | Libellé écriture |
| 8 | Sens | `D` / `C` | Sens |
| 9 | Montant | `16975,66` | Montant |
| 10 | Débit | `16975,66` | Montant débit |
| 11 | Crédit | | Montant crédit |

Utilisez soit *Sens + Montant* (colonnes 8-9), soit *Débit / Crédit* (colonnes 10-11) dans le format.

## Comptes par défaut (modifiables)

| Ligne | Compte | Sens |
|-------|--------|------|
| Rémunérations brutes | 617100 | D |
| Charges sociales patronales (CNSS, AMO, AF, TFP, CIMR, mutuelle) | 617400 | D |
| Avances et acomptes récupérés | 343100 | C |
| CNSS (salarial + patronal + AF + TFP) | 444100 | C |
| AMO (versée à la CNSS) | 444100 | C |
| CIMR | 444300 | C |
| Mutuelle | 444800 | C |
| IR retenu à la source | 445250 | C |
| Retenues diverses (prêts, oppositions) | 448700 | C |
| Rémunérations dues au personnel (net à payer) | 443200 | C |

Si les comptes Sage ont une longueur fixe (par ex. 8), réglez « Longueur des comptes » : `6171` devient `61710000`.
Les comptes tiers (CNSS, DGI…) ne sont renseignés que si vous les saisissez, car Sage refuse un tiers inexistant.
L'option « Net par salarié » crédite le 4432 par salarié avec le matricule comme compte tiers.

## Créer le format dans Sage 100 Comptabilité i7

1. *Fichier ▸ Format import/export paramétrable ▸ Nouveau*, type **Écritures comptables**, fichier **délimité**, séparateur `;`.
2. Ajoutez les champs dans l'ordre du tableau ci-dessus (format de date `JJMMAA`, séparateur décimal `,`).
3. Enregistrez le format (`.ema`), puis *Fichier ▸ Import ▸ Format paramétrable*, choisissez le fichier `.txt`.
4. En cas d'erreur, exportez une écriture existante avec le même format et comparez les deux fichiers.
