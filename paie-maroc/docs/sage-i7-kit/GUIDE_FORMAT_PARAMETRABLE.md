# Créer dans Sage 100 Comptabilité i7 le format paramétrable « Radex — OD de paie »

Ce guide décrit, écran par écran, le format d'import qui lit exactement le fichier
`SAGE100_I7_PAIE_AAAAMM.txt` produit par Radex Paie & RH (configuration Sage par défaut).

> **À propos des libellés d'écran.** Les noms de menus et d'options ci-dessous suivent Sage 100 Comptabilité
> i7 ; ils peuvent varier légèrement selon la version (v7, v8, 100c). Les points que nous n'avons pas pu
> vérifier sur une installation Sage sont signalés « *(à vérifier)* ». En cas de doute, la méthode sûre est
> décrite à la fin : exporter une écriture avec le format puis comparer.

## Le fichier à lire

Exemple (première ligne du fichier de décembre 2026) :

```
OD;311226;PAIE202612;61710000;;SIEGE;Salaires bruts 12/26 SIEGE;D;821906,07;821906,07;
```

| Caractéristique | Valeur |
|---|---|
| Type | Texte **délimité** |
| Séparateur de champs | **Point-virgule** `;` |
| Délimiteur de texte | **Aucun** (aucun guillemet dans le fichier) |
| Fin de ligne | CRLF (Windows) |
| Encodage | **ANSI / Windows-1252** |
| Ligne d'en-tête | **Non** (option Radex « Inclure l'en-tête » désactivée par défaut) |
| Lignes par écriture | 1 ligne = 1 ligne d'écriture ; toutes les lignes du mois ont la même pièce |

## Étape 1 — Nouveau format

1. *Fichier ▸ Format import/export paramétrable…* *(intitulé exact du menu à vérifier selon la version)*.
2. *Nouveau*. Donnez un nom : `RADEX_PAIE_OD`.
3. **Type d'enregistrement / type de format** : *Écritures comptables*.
4. **Type de fichier** : *Délimité* (et non *Longueur fixe*).
5. **Séparateur de champs** : *Point-virgule*. **Délimiteur de texte / chaîne** : *aucun*.
6. **Première ligne = intitulés de colonnes / en-tête** : **non cochée**.
7. **Encodage / jeu de caractères**, si l'option est proposée : *ANSI (Windows)*. *(à vérifier : toutes les
   versions n'affichent pas ce choix ; l'ANSI est alors le comportement par défaut.)*

## Étape 2 — Les 11 colonnes, dans cet ordre

Ajoutez les champs dans l'ordre exact des colonnes du fichier. « Champ Sage » est le nom du champ dans la
liste des champs disponibles du type *Écritures comptables*.

| Col. | Contenu Radex | Exemple | Champ Sage à choisir | Format / propriétés |
|---:|---|---|---|---|
| 1 | Code journal | `OD` | **Code journal** | Texte |
| 2 | Date d'écriture | `311226` | **Date** (date d'écriture) | Format **JJMMAA** (6 caractères, sans séparateur) |
| 3 | N° de pièce | `PAIE202612` | **N° pièce** | Texte (10 caractères ; Sage accepte jusqu'à 13) |
| 4 | Compte général | `61710000` | **N° compte général** | Texte |
| 5 | Compte tiers | *(vide)* | **N° compte tiers** | Texte ; vide = pas de tiers |
| 6 | Section analytique (site) | `SIEGE` | **Section analytique** *(+ plan analytique)* **ou colonne non importée** | Voir « Colonne 6 » ci-dessous |
| 7 | Libellé | `Salaires bruts 12/26 SIEGE` | **Libellé écriture** | Texte, 35 caractères maximum |
| 8 | Sens | `D` / `C` | **Sens** — *option A* | `D` = débit, `C` = crédit *(codage à vérifier, voir ci-dessous)* |
| 9 | Montant | `821906,07` | **Montant** — *option A* | Numérique, **séparateur décimal virgule**, 2 décimales, sans séparateur de milliers |
| 10 | Débit | `821906,07` ou vide | **Montant débit** — *option B* | Numérique, virgule décimale ; vide = 0 |
| 11 | Crédit | vide ou montant | **Montant crédit** — *option B* | Numérique, virgule décimale ; vide = 0 |

### Montants : une seule paire de colonnes

Le fichier porte le montant de deux façons équivalentes. N'en rattachez **qu'une** à Sage, sinon le montant
serait lu deux fois (écriture déséquilibrée ou doublée) :

- **Option B — recommandée : colonnes 10 et 11** (*Montant débit* / *Montant crédit*). Pas de codage du sens
  à paramétrer ; une colonne vide vaut zéro.
- **Option A : colonnes 8 et 9** (*Sens* + *Montant*). À n'utiliser que si votre format sait lire `D`/`C` comme
  sens *(dans certaines versions le sens est attendu sous une autre forme : à vérifier dans les propriétés
  du champ Sens)*.

### Colonnes non importées (6, et 8-9 ou 10-11)

Les colonnes que vous ne rattachez pas à un champ Sage doivent tout de même être **déclarées à leur place**
pour que les suivantes restent alignées. Selon la version, choisissez pour ces positions un champ du type
« *Non géré* », « *Ignorer* » ou « *Zone libre* » *(intitulé à vérifier)*. Si votre version ne propose aucun
champ de ce type :

- pour la **colonne 6**, rattachez-la à la section analytique et créez les sections `SIEGE`, `AGADIR`,
  `TANGER` (README, prérequis 5) ;
- pour les **montants**, gardez l'option B et placez les colonnes 8-9 sur un champ texte sans effet
  (par exemple *Référence* / *N° de facture*) *(à vérifier : ne choisissez pas un champ que vous utilisez
  déjà)*.

### Colonne 6 — section analytique

La colonne 6 contient le code du site Radex. Pour l'importer en analytique, le format doit savoir dans quel
**plan analytique** créer la ligne : choisissez le plan (ex. « Sites ») dans les propriétés du champ
*Section analytique* *(à vérifier)*. Les sections doivent exister avant l'import, et le montant analytique
est égal au montant de la ligne générale.

## Étape 3 — Enregistrer

Enregistrez le format : Sage crée un fichier `.ema` (ex. `RADEX_PAIE_OD.ema`), réutilisable chaque mois.
Gardez-en une copie avec la sauvegarde du dossier.

## Étape 4 — Tester avant le premier vrai import

1. Sur une **copie** du dossier Sage (ou un dossier de test), importez `SAGE100_I7_PAIE_202612.txt`
   (*Fichier ▸ Import ▸ Format paramétrable…*).
2. Vérifiez : 29 lignes, une pièce `PAIE202612` au 31/12/2026, journal équilibré à **2034815,11**, totaux par
   compte égaux au tableau du README.
3. Si un point diffère : saisissez une petite OD à la main, exportez-la avec le même format
   (*Fichier ▸ Export ▸ Format paramétrable…*) et comparez le fichier exporté avec celui de Radex —
   l'écart montre directement l'option mal réglée (date, décimales, ordre des colonnes, encodage).

## Correspondance avec les options Radex (Paramètres société ▸ Comptabilité Sage)

| Option Radex | Valeur par défaut | Effet sur le fichier | Réglage du format Sage |
|---|---|---|---|
| Code journal | `OD` | Colonne 1 | Le journal doit exister dans Sage |
| Longueur des comptes | 8 | `61710000` ; avec 0 (tel que saisi) : `617100` | Comptes créés à la même longueur |
| Décimales à la virgule | oui | `1234,56` | Séparateur décimal *virgule* (sinon *point*) |
| Inclure l'en-tête | non | Pas de ligne de titres | Si activé : ignorer la première ligne |
| UTF-8 | non (ANSI) | Windows-1252 | Laisser ANSI |
| Net par salarié | non | Une ligne 443200 par site | Si activé : une ligne 443200 par salarié, matricule en compte tiers (les tiers doivent exister dans Sage) |
