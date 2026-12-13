# Radex Paie & RH

Radex Paie & RH, édité par Radex, est une application de bureau propriétaire, en français, destinée aux responsables RH au Maroc. Elle calcule et contrôle la paie, conserve les données localement, prépare les déclarations CNSS e-BDS et génère des remises bancaires traçables.

[Télécharger la dernière version](https://paie.radex.ma/telecharger/) · [Nouveautés](https://paie.radex.ma/changelog/) · [Support et signalement d’un problème](https://paie.radex.ma/support/)

> Dépôt privé, à usage interne de Radex. Ne pas redistribuer le code source.

> Les premiers paquets sont des préversions auto-signées. SmartScreen ou Gatekeeper peut afficher un avertissement ; vérifiez `SHA256SUMS.txt`, publié avec chaque version sur `paie-dl.radex.ma` (voir [Vérifier un téléchargement](https://paie.radex.ma/telecharger/#verifier)).

## Points forts

- Parcours guidé en français, avec validation avant chaque export.
- Montants calculés en centimes entiers, jamais en virgule flottante.
- Base PostgreSQL 17 embarquée (service local : agent launchd sur macOS, service Windows « RadexPaieRHDB »), migration automatique de l'ancienne base SQLite, pagination par curseur et traitements en flux pour des volumes très importants.
- Premier compte administrateur local, rôles séparés et mots de passe Argon2id.
- Fiche salarié unique, historique mensuel, reprise du mois précédent et clôture réversible.
- Configuration multi-pointeuses ZKTeco, avec profil MB10-VL et liaison des identifiants salariés.
- Exports CSV, SIMT500 segmenté et ISO 20022, à confirmer avec la banque destinataire.
- Moteur CNSS e-BDS A00–A03 vers B00–B06, y compris entrants, sorties et cas particuliers.
- Tests unitaires des calculs, contrôles de longueur, totaux et sommes de contrôle.

## Changement de nom

L’application s’appelle désormais **Radex Paie & RH**. Les installations existantes sont migrées automatiquement (données, base PostgreSQL, service, raccourcis) au premier démarrage validé de la nouvelle version ; les installations MSIX installent une fois le nouveau paquet puis peuvent retirer l’ancien. Détails : [paie-maroc/README.md](paie-maroc/README.md#changement-de-nom-migration-des-anciennes-installations).

## Développement

```bash
cd paie-maroc
make test
make dev
make build
```

Prérequis : Go 1.27.2+, Node.js 24+ et Wails 2.15. Les règles légales et formats bancaires sont versionnés ; faites toujours valider le premier fichier par la banque et le premier BDS par la CNSS avant un envoi réel.

## Licence

Logiciel propriétaire — © 2026 Radex. Tous droits réservés. Voir [LICENSE](LICENSE) et le contrat de licence utilisateur final sur <https://paie.radex.ma/conditions>. Les composants open source inclus restent soumis à leur propre licence : [paie-maroc/THIRD_PARTY_NOTICES.md](paie-maroc/THIRD_PARTY_NOTICES.md).
