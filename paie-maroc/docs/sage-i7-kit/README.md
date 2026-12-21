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
   | 34310000 | Avances et acomptes au personnel |
   | 44320000 | Rémunérations dues au personnel |
   | 44410000 | Caisse nationale de sécurité sociale / Assurance maladie obligatoire (AMO) |
   | 44430000 | Caisses de retraite (CIMR) |
   | 44480000 | Mutuelles |
   | 44525000 | État, IR retenu à la source |
   | 44870000 | Créditeurs divers, retenues salaires |
   | 47100000 | Compte d'attente (écart de paie) |
   | 61710000 | Rémunérations du personnel |
   | 61740000 | Charges sociales |

   *Import du plan comptable* : nous n'avons pas pu vérifier si la i7 permet d'importer des comptes généraux
   (par un format paramétrable ou par l'import au format Sage) ; la création manuelle des 10 comptes est donc
   la procédure retenue. `PLAN_COMPTABLE_PAIE.csv` (ANSI, `;`) sert de liste.
5. **Sections analytiques (colonne 6 du fichier)** : chaque ligne porte le site (`SIEGE`, `AGADIR`, `TANGER`).
   Deux possibilités :
   - **avec analytique** : créez un plan analytique (ex. « Sites ») avec les sections `SIEGE`, `AGADIR`,
     `TANGER` (*Structure ▸ Plan analytique*) et rattachez la colonne 6 à la section analytique dans le format ;
   - **sans analytique** : ne rattachez pas la colonne 6 à un champ Sage (voir le guide du format, « colonnes
     non importées »). Les sites restent visibles dans le libellé de chaque ligne (`… 12/26 SIEGE`).
6. **Longueur des comptes** : Radex écrit par défaut des comptes de 8 caractères (*Paramètres société ▸
   Comptabilité Sage ▸ Longueur des comptes* = 8 : `617100` devient `61710000`). Si le dossier Sage utilise une
   autre longueur, réglez-la dans Radex (0 = tel que saisi), créez les comptes à cette longueur et régénérez le fichier.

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

**Total du journal : débit 2034815,11 = crédit 2034815,11** (coût employeur total de décembre).

| Compte | Intitulé | Sens | Montant (MAD) | Rapprochement livre de paie |
|---|---|---|---:|---|
| 61710000 | Rémunérations du personnel | Débit | 1713057,59 | Total brut |
| 61740000 | Charges sociales | Débit | 321757,52 | Cotisations patronales (CNSS, AF, TFP, AMO, CIMR, mutuelle) |
| 34310000 | Avances et acomptes au personnel | Crédit | 11300,00 | Avances sur salaire |
| 44410000 | CNSS et AMO | Crédit | 323494,87 | CNSS 219815,03 (salariale 29823,91 + patronale 59780,94 + AF 104168,18 + TFP 26042,00) + AMO 103679,84 (salariale 36784,36 + patronale 66895,48) |
| 44430000 | CIMR | Crédit | 86994,73 | CIMR salariale 37823,81 + patronale 49170,92 |
| 44480000 | Mutuelles | Crédit | 28040,00 | Mutuelle salariale 12340,00 + patronale 15700,00 |
| 44525000 | État, IR retenu à la source | Crédit | 237900,66 | Prélèvement IGR |
| 44870000 | Créditeurs divers, retenues | Crédit | 3100,00 | Retenues diverses (remboursements de prêts) |
| 44320000 | Rémunérations dues au personnel | Crédit | 1343984,85 | Net à payer |
| 47100000 | Compte d'attente | — | 0,00 | Écart de l'OD (aucun ici) |

Par défaut, l'AMO (versée à la CNSS) est créditée sur le 44410000 avec la CNSS (deux lignes par site, « CNSS AF TFP » et
« AMO »). Les paramètres enregistrés jusqu’à la v0.5.29 gardent leur compte AMO (44450000). Un écart éventuel de l'OD est
passé au compte d'attente 47100000, avec un avertissement à l'export.

Par section (site), chaque bloc est équilibré :

| Section | Débit = Crédit (MAD) |
|---|---:|
| SIEGE | 977792,38 |
| AGADIR | 565712,66 |
| TANGER | 491310,07 |

Détail par site (MAD) :

| Compte | SIEGE | AGADIR | TANGER |
|---|---:|---:|---:|
| 61710000 (D) | 821906,07 | 478425,70 | 412725,82 |
| 61740000 (D) | 155886,31 | 87286,96 | 78584,25 |
| 34310000 (C) | 5200,00 | 1100,00 | 5000,00 |
| 44410000 CNSS (C) | 99860,14 | 64404,58 | 55550,31 |
| 44410000 AMO (C) | 49850,71 | 28840,54 | 24988,59 |
| 44430000 (C) | 50708,29 | 17258,60 | 19027,84 |
| 44480000 (C) | 13540,00 | 6980,00 | 7520,00 |
| 44525000 (C) | 132823,39 | 57276,04 | 47801,23 |
| 44870000 (C) | 2300,00 | — | 800,00 |
| 44320000 (C) | 623509,85 | 389852,90 | 330622,10 |

Contrôle rapide : `61710000 + 61740000 = 2034815,11` et la somme des crédits est égale au même montant.
Le solde de 44320000 (1343984,85) doit ensuite être soldé par le règlement des salaires (virement bancaire).

## 5. Dépannage

| Symptôme dans Sage | Cause probable | Solution |
|---|---|---|
| Accents remplacés par `Ã©`, `?` ou carrés | Fichier lu dans un autre encodage | Le fichier est en **ANSI (Windows-1252)** : ne l'ouvrez/enregistrez pas avec un éditeur qui le convertit en UTF-8. Dans Radex, l'option « UTF-8 » doit rester **décochée**. |
| Toutes les données dans une seule colonne / « nombre de champs incorrect » | Mauvais séparateur | Format **délimité**, séparateur **point-virgule** `;` (pas tabulation, pas virgule). |
| Première ligne rejetée | En-tête présent | Le fichier n'a **pas** d'en-tête. Si vous activez « Inclure l'en-tête » dans Radex, indiquez dans le format qu'il faut ignorer la première ligne. |
| « Date invalide » ou écritures en 2012/2031 | Format de date | Date sur 6 caractères **JJMMAA** (`311226` = 31/12/2026). Exercice 2026 ouvert et période non clôturée. |
| Montants ×100 ou décimales perdues | Séparateur décimal | Montants avec **virgule** (`1713057,59`), sans séparateur de milliers. Si vous désactivez « Décimales à la virgule » dans Radex, le point est utilisé : réglez le format en conséquence. |
| « Compte inexistant » | Compte non créé ou longueur différente | Créez les 10 comptes ; si le dossier impose une longueur fixe, alignez **Paramètres société Radex ▸ Comptabilité Sage ▸ Longueur des comptes** (8 par défaut → `61710000`). |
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
10 sorties avec solde de tout compte, 116 salariés en décembre ; masse brute annuelle 13101534,12 MAD,
charges patronales 2627150,39, IR 953317,50, net payé 10928645,53 (détail : `SIMULATION_2026_MENSUEL.csv`).
