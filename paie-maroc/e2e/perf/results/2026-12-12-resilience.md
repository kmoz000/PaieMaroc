# Radex Paie & RH — resilience — 2026-12-12T22:53:45.568Z

Durée 231.8 s · mémoire dispo au début 6051 MB · swap 3107 MB · échelle 1 · comparé à 2026-12-12T21:39:49.702Z

| Mesure | Taille | Valeur | p95 | Unité | Budget | Préc. | Δ % |
| --- | --- | ---: | ---: | --- | ---: | ---: | ---: |
| crash.saves_committed_before_kill | - | 215 |  | count |  | 213 | 0.9 |
| scenario.kill-mid-save | - | pass |  | result |  |  |  |
| crash.close_ms | 1000 | 122.9 |  | ms |  | 123.3 | -0.3 |
| scenario.kill-mid-close | - | pass |  | result |  |  |  |
| crash.import_rows_committed_before_kill | - | 5000 |  | rows |  | 5000 | 0 |
| scenario.kill-mid-import | - | pass |  | result |  |  |  |
| crash.restart_after_power_loss | 1000 | 1048.2 |  | ms |  | 1029.9 | 1.8 |
| scenario.power-loss | - | pass |  | result |  |  |  |
| pgkill.error_message | - | Base de données indisponible — nouvel essai en cours, réessayez dans quelques secondes. |  | text |  |  |  |
| pgkill.ui_text | - | Radex Paie & RH POSTE LOCAL Espace de paie sécurisé Impossible d’ouvrir Radex Paie & RH Base de données indisponible — nouvel essai en cours, réessayez dans quelques secondes. |  | text |  |  |  |
| pgkill.recovers_without_restart | - | oui |  | text |  |  |  |
| scenario.kill-postgres | - | pass |  | result |  |  |  |
| twoinstances.second_ready | 1000 | 406.9 |  | ms |  | 399.6 | 1.8 |
| scenario.two-instances | - | pass |  | result |  |  |  |
| schemalock.start_with_writer_busy | 1000 | 366.7 |  | ms |  | 363.3 | 0.9 |
| scenario.schema-lock | - | pass |  | result |  |  |  |
| diskfull.backup_error | - | création de la sauvegarde: disque plein : libérez de l'espace ou choisissez un autre emplacement (/Volumes/PaieE2EFull83408/sauvegarde.paiebak.tmp-225408.613130000) |  | text |  |  |  |
| diskfull.pdf_error | - | écriture du fichier: disque plein : libérez de l'espace ou choisissez un autre emplacement (/Volumes/PaieE2EFull83408/bulletins.pdf) |  | text |  |  |  |
| scenario.disk-full | - | pass |  | result |  |  |  |
| readonly.error | - | démarrage de la base PostgreSQL: accès refusé : vérifiez les droits sur ce dossier ou choisissez un autre emplacement (/var/folders/4b/x_q48fhs6yq8__330lczr1540000gn/T/paie-e2e-run.J0ML9w/res-readonly |  | text |  |  |  |
| readonly.ui_text | - | Radex Paie & RH POSTE LOCAL Espace de paie sécurisé Impossible d’ouvrir Radex Paie & RH démarrage de la base PostgreSQL: accès refusé : vérifiez les droits sur ce dossier ou choisissez un autre emplac |  | text |  |  |  |
| scenario.read-only | - | pass |  | result |  |  |  |
| relay.offline_queue | - | 20 |  | changes |  | 20 | 0 |
| relay.converge_after_outage | - | 7093.6 |  | ms |  | 7105.3 | -0.2 |
| scenario.relay-down | - | pass |  | result |  |  |  |
| relay.converge_slow | - | 2064.4 |  | ms |  | 2061 | 0.2 |
| scenario.relay-slow | - | pass |  | result |  |  |  |
| relay.converge_after_flapping | - | 36231 |  | ms |  | 36377.5 | -0.4 |
| scenario.relay-flapping | - | pass |  | result |  |  |  |
| relay.converge_after_restart | - | 75558.1 |  | ms |  | 75689.7 | -0.2 |
| scenario.relay-restart | - | pass |  | result |  |  |  |
| relay.converge_after_429 | - | 3073.4 |  | ms |  | 3078.2 | -0.2 |
| relay.min_gap_after_429 | - | 3004 |  | ms |  | 3005 | 0 |
| scenario.relay-429 | - | pass |  | result |  |  |  |
| update.garbage_state | - | error: manifeste de mise à jour non signé ou altéré |  | text |  |  |  |
| scenario.update-garbage | - | pass |  | result |  |  |  |
| update.http500_state | - | error: serveur de mises à jour: 500 Internal Server Error (stable/manifest.json) |  | text |  |  |  |
| scenario.update-500 | - | pass |  | result |  |  |  |
| update.down_state | - | error: serveur de mises à jour injoignable: Get "http://127.0.0.1:65461/stable/manifest.json": EOF |  | text |  |  |  |
| scenario.update-down | - | pass |  | result |  |  |  |
| update.binding_latency_during_hang | - | 13.1 |  | ms |  | 12.5 | 4.8 |
| update.state_after_17s_hang | - | error |  | text |  |  |  |
| update.ui_status | - | Dernière recherche impossible : serveur de mises à jour injoignable : aucune réponse pour le manifeste en 15 s, réessayez plus tard. |  | text |  |  |  |
| scenario.update-slow | - | pass |  | result |  |  |  |
