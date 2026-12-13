# Importer la paie de décembre 2026 dans Sage 100 Comptabilité i7

Kit d'import de l'OD de paie de **décembre 2026** produite par **Radex Paie & RH** pour la société de
simulation *ATLAS LOGISTIQUE ET DISTRIBUTION SARL* (3 sites : Casablanca siège, Agadir, Tanger ;
116 salariés payés en décembre). Toutes les écritures sont au plan comptable marocain (CGNC).

> Les données sont fictives (simulation annuelle déterministe, voir « Origine du kit » en fin de document).
> Les montants ci-dessous sont ceux du fichier fourni : ils servent de référence pour contrôler l'import.
>
> **Non vérifié sur une installation Sage.** Le fichier a été contrôlé par un lecteur indépendant qui applique
> les règles du format paramétrable, mais aucun import réel dans Sage 100 i7 n'a été fait. Les chemins de menus,
> noms d'options et propriétés de comptes cités ici suivent la documentation usuelle de Sage 100 et peuvent
> différer selon la version : ils sont à confirmer dans votre installation.

## Contenu du kit

| Fichier | Rôle |
|---|---|
| `SAGE100_I7_PAIE_202612.txt` | **Fichier à importer** : OD de paie de décembre 2026 (29 lignes, ANSI Windows-1252, séparateur `;`, CRLF). |
| `GUIDE_FORMAT_PARAMETRABLE.md` | Création pas à pas, dans Sage, du format paramétrable qui lit ce fichier. |
| `PLAN_COMPTABLE_PAIE.csv` | Les 10 comptes généraux utilisés (n° CGNC + intitulé) à créer avant l'import. |
| `TOTAUX_CONTROLE_202612.csv` | Totaux attendus par compte, par section (site) et totaux de paie. |
| `Livre_de_paie_2026-12.pdf` | Livre de paie de décembre (édition Radex), pour le rapprochement. |
| `LIVRE_PAIE_202612.csv` | Le même livre de paie, rubriques × salariés (Excel). |
| `ETAT_ANNUEL_SALAIRES_2026.csv` | État annuel par salarié (base de l'état 9421), mois clôturés 2026. |
| `SIMULATION_2026_MENSUEL.csv` | Totaux de paie des 12 mois de 2026 (effectif, brut, charges, IR, net). |

## 1. Prérequis dans Sage 100 Comptabilité i7

1. **Dossier société** ouvert avec un utilisateur autorisé à importer (droits « Fichier ▸ Import »).
2. **Exercice 2026 ouvert** (01/01/2026 – 31/12/2026) et **décembre 2026 non clôturé**
   (*Traitement ▸ Clôture des journaux* : la période 12/2026 du journal OD ne doit pas être clôturée).
3. **Journal** `OD` de type *Général* (par exemple intitulé « Opérations diverses — Paie »).
   Pour un journal de paie dédié, créez-le (ex. `PAI`) dans Sage **et** saisissez le même code dans
   Radex (*Paramètres société ▸ Comptabilité Sage ▸ Code journal*), puis régénérez le fichier.
4. **Comptes généraux** : les 10 comptes ci-dessous doivent exister (sinon Sage rejette la ligne
   « compte inexistant »). Création : *Structure ▸ Plan comptable ▸ Ajouter* (bouton `+`), un compte par ligne
   de `PLAN_COMPTABLE_PAIE.csv` : n° de compte et intitulé ; gardez le type de compte de détail (mouvementable)
   et la nature que Sage propose ou celle de votre plan habituel *(à vérifier)*. N'exigez pas de compte tiers
   ni d'analytique obligatoire sur ces comptes, sauf si vous configurez les sections (point 5).

   | Compte | Intitulé |
   |---|---|
   | 343100 | Avances et acomptes au personnel |
   | 443200 | Rémunérations dues au personnel |
   | 444100 | Caisse nationale de sécurité sociale |
   | 444300 | Caisses de retraite (CIMR) |
   | 444500 | Assurance maladie obligatoire (AMO) |
   | 444800 | Mutuelles |
   | 445250 | État, IR retenu à la source |
   | 448700 | Créditeurs divers, retenues salaires |
   | 617100 | Rémunérations du personnel |
   | 617400 | Charges sociales |

   *Import du plan comptable* : nous n'avons pas pu vérifier si la i7 permet d'importer des comptes généraux
   (par un format paramétrable ou par l'import au format Sage) ; la création manuelle des 10 comptes est donc
   la procédure retenue. `PLAN_COMPTABLE_PAIE.csv` (ANSI, `;`) sert de liste.
5. **Sections analytiques (colonne 6 du fichier)** : chaque ligne porte le site (`SIEGE`, `AGADIR`, `TANGER`).
   Deux possibilités :
   - **avec analytique** : créez un plan analytique (ex. « Sites ») avec les sections `SIEGE`, `AGADIR`,
     `TANGER` (*Structure ▸ Plan analytique*) et rattachez la colonne 6 à la section analytique dans le format ;
   - **sans analytique** : ne rattachez pas la colonne 6 à un champ Sage (voir le guide du format, « colonnes
     non importées »). Les sites restent visibles dans le libellé de chaque ligne (`… 12/26 SIEGE`).
6. **Longueur des comptes** : si le dossier Sage impose des comptes de longueur fixe (ex. 8 caractères),
   réglez la même longueur dans Radex (*Paramètres société ▸ Comptabilité Sage ▸ Longueur des comptes* = 8) :
   `617100` devient `61710000`. Créez alors les comptes à 8 caractères et régénérez le fichier.

## 2. Créer le format d'import (une seule fois)

Suivez `GUIDE_FORMAT_PARAMETRABLE.md` : format **délimité**, séparateur **point-virgule**, 11 colonnes dans
l'ordre `Journal;Date;Pièce;Compte;Tiers;Section;Libellé;Sens;Montant;Débit;Crédit`, date **JJMMAA**,
montants avec **virgule** décimale, **sans ligne d'en-tête**. Enregistrez-le (fichier `.ema`), par exemple
`RADEX_PAIE_OD.ema`.

> Le kit ne contient pas de fichier `.ema` : sa structure n'est pas documentée publiquement par Sage et un
> fichier reconstitué risquerait d'être lu de travers. Le format se crée en quelques minutes avec le guide.

## 3. Importer

1. Sauvegardez le dossier Sage (*Fichier ▸ Sauvegarder* ou copie de la base).
2. *Fichier ▸ Import ▸ Format paramétrable…*
3. Choisissez le format `RADEX_PAIE_OD.ema`, puis le fichier `SAGE100_I7_PAIE_202612.txt`.
4. Lancez l'import ; à la fin, Sage affiche un compte rendu (nombre d'écritures importées, rejets).
   Attendu : **29 lignes**, **0 rejet**, une seule pièce `PAIE202612` datée du **31/12/2026**.

## 4. Contrôler le résultat

Ouvrez le journal OD de décembre 2026 (*Traitement ▸ Saisie par pièce* ou *Saisie journal*, ou l'état
*Journal* / *Balance générale* filtré sur 12/2026) et comparez avec les totaux ci-dessous
(identiques à `TOTAUX_CONTROLE_202612.csv` et au livre de paie).

**Total du journal : débit 2030585,89 = crédit 2030585,89** (coût employeur total de décembre).

| Compte | Intitulé | Sens | Montant (MAD) | Rapprochement livre de paie |
|---|---|---|---:|---|
| 617100 | Rémunérations du personnel | Débit | 1709330,09 | Total brut |
| 617400 | Charges sociales | Débit | 321255,80 | Cotisations patronales (CNSS, AF, TFP, AMO, CIMR, mutuelle) |
| 343100 | Avances et acomptes au personnel | Crédit | 11300,00 | Avances sur salaire |
| 444100 | CNSS | Crédit | 219516,83 | CNSS salariale 29823,91 + patronale 59780,94 + AF 103929,62 + TFP 25982,36 |
| 444500 | AMO | Crédit | 103442,40 | AMO salariale 36700,12 + patronale 66742,28 |
| 444300 | CIMR | Crédit | 86905,71 | CIMR salariale 37785,11 + patronale 49120,60 |
| 444800 | Mutuelles | Crédit | 28040,00 | Mutuelle salariale 12340,00 + patronale 15700,00 |
| 445250 | État, IR retenu à la source | Crédit | 236795,58 | Prélèvement IGR |
| 448700 | Créditeurs divers, retenues | Crédit | 3100,00 | Retenues diverses (remboursements de prêts) |
| 443200 | Rémunérations dues au personnel | Crédit | 1341485,37 | Net à payer |

Par section (site), chaque bloc est équilibré :

| Section | Débit = Crédit (MAD) |
|---|---:|
| SIEGE | 975893,57 |
| AGADIR | 564291,73 |
| TANGER | 490400,59 |

Détail par site (MAD) :

| Compte | SIEGE | AGADIR | TANGER |
|---|---:|---:|---:|
| 617100 (D) | 820233,57 | 477168,20 | 411928,32 |
| 617400 (D) | 155660,00 | 87123,53 | 78472,27 |
| 343100 (C) | 5200,00 | 1100,00 | 5000,00 |
| 444100 (C) | 99726,34 | 64303,98 | 55486,51 |
| 444500 (C) | 49744,22 | 28760,42 | 24937,76 |
| 444300 (C) | 50666,20 | 17238,93 | 19000,58 |
| 444800 (C) | 13540,00 | 6980,00 | 7520,00 |
| 445250 (C) | 132296,30 | 56910,61 | 47588,67 |
| 448700 (C) | 2300,00 | — | 800,00 |
| 443200 (C) | 622420,51 | 388997,79 | 330067,07 |

Contrôle rapide : `617100 + 617400 = 2030585,89` et la somme des crédits est égale au même montant.
Le solde de 443200 (1341485,37) doit ensuite être soldé par le règlement des salaires (virement bancaire).

## 5. Dépannage

| Symptôme dans Sage | Cause probable | Solution |
|---|---|---|
| Accents remplacés par `Ã©`, `?` ou carrés | Fichier lu dans un autre encodage | Le fichier est en **ANSI (Windows-1252)** : ne l'ouvrez/enregistrez pas avec un éditeur qui le convertit en UTF-8. Dans Radex, l'option « UTF-8 » doit rester **décochée**. |
| Toutes les données dans une seule colonne / « nombre de champs incorrect » | Mauvais séparateur | Format **délimité**, séparateur **point-virgule** `;` (pas tabulation, pas virgule). |
| Première ligne rejetée | En-tête présent | Le fichier n'a **pas** d'en-tête. Si vous activez « Inclure l'en-tête » dans Radex, indiquez dans le format qu'il faut ignorer la première ligne. |
| « Date invalide » ou écritures en 2012/2031 | Format de date | Date sur 6 caractères **JJMMAA** (`311226` = 31/12/2026). Exercice 2026 ouvert et période non clôturée. |
| Montants ×100 ou décimales perdues | Séparateur décimal | Montants avec **virgule** (`1709330,09`), sans séparateur de milliers. Si vous désactivez « Décimales à la virgule » dans Radex, le point est utilisé : réglez le format en conséquence. |
| « Compte inexistant » | Compte non créé ou longueur différente | Créez les 10 comptes ; si le dossier impose une longueur fixe, alignez **Paramètres société Radex ▸ Comptabilité Sage ▸ Longueur des comptes** (ex. 8 → `61710000`). |
| « Section inexistante » | Colonne 6 rattachée sans plan analytique | Créez les sections `SIEGE`, `AGADIR`, `TANGER` ou ne rattachez pas la colonne 6. |
| « Tiers inexistant » | Compte tiers saisi dans Radex qui n'existe pas dans Sage | Laissez les tiers vides dans Radex ou créez-les dans Sage. |
| Écriture déséquilibrée | Fichier modifié à la main, ou une des deux paires Sens/Montant et Débit/Crédit rattachée deux fois | N'utilisez qu'**une** paire de colonnes montant (voir le guide). Le fichier fourni est équilibré par pièce et par site. |
| Libellé tronqué | Libellé > 35 caractères | Les libellés Radex font au plus 35 caractères ; un code site très long est tronqué en fin de libellé. |

En dernier recours : saisissez à la main une petite écriture OD dans Sage, **exportez-la avec le même format
paramétrable** (*Fichier ▸ Export ▸ Format paramétrable*) et comparez le fichier obtenu à
`SAGE100_I7_PAIE_202612.txt` (ordre des colonnes, date, décimales, encodage).

## Origine du kit

Le fichier a été produit par le même chemin que l'écran *Exports & Sage 100* de Radex (salariés de la
période clôturée → calcul de paie → export « Sage 100 Compta i7 » avec la configuration Sage par défaut),
à partir de la simulation annuelle 2026 (`seeder -dsn <url> year -year 2026`, puis
`seeder -dsn <url> sage-kit -period 2026-12 -out <dossier>`). Il est relu par un contrôleur indépendant
(`internal/sagecheck`) : encodage Windows-1252, 11 champs par ligne, CRLF, date JJMMAA en décembre 2026,
journal `OD`, comptes présents dans le plan, montants `0,00`, sens cohérent, libellés ≤ 35 caractères,
pièce et sections équilibrées, totaux par compte égaux aux totaux de paie.

Simulation 2026 (12 mois créés, calculés et clôturés dans l'ordre) : 112 salariés au 1er janvier, 14 entrées,
10 sorties avec solde de tout compte, 116 salariés en décembre ; masse brute annuelle 13045698,69 MAD,
charges patronales 2618799,61, IR 944145,51, net payé 10884223,49 (détail : `SIMULATION_2026_MENSUEL.csv`).
