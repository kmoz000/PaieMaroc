# Application PaieMaroc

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

La génération e-BDS demande uniquement le fichier préétabli CNSS du mois. PaieMaroc rapproche ensuite ce fichier avec la période active enregistrée, détecte les nouveaux entrants et produit le BDS contrôlé sans second fichier de saisie.

Au premier lancement, l’application exige la création d’un administrateur local. Les salariés sont uniques, tandis que les jours, salaires et avances sont enregistrés par mois. Une nouvelle période peut reprendre la précédente; une clôture peut être rouverte ou supprimée par un administrateur.

Le module de présence configure plusieurs pointeuses ZKTeco selon leur famille (`standalone`, `adms` ou `biotime`). Le MB10-VL est le profil prioritaire. PaieMaroc conserve les identifiants de liaison et les événements utiles, jamais les gabarits de visage ou d’empreinte.

La passerelle Pointeuses distingue trois chemins : lecture Standalone sortante sur le LAN, collecteur PUSH/ADMS entrant après consentement pare-feu, et accès distant par WireGuard en espace utilisateur. WireGuard ne crée ni interface noyau ni route système; seules les pointeuses explicitement marquées « Tunnel privé » utilisent les sous-réseaux autorisés. Voir [`docs/POINTER_CONNECTIVITY.md`](docs/POINTER_CONNECTIVITY.md).
