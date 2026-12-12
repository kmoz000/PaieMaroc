# Radex Paie & RH — resilience — 2026-12-12T21:39:49.702Z

Durée 550.1 s · mémoire dispo au début 6210 MB · swap 3131 MB · échelle 1

| Mesure | Taille | Valeur | p95 | Unité | Budget | Préc. | Δ % |
| --- | --- | ---: | ---: | --- | ---: | ---: | ---: |
| crash.saves_committed_before_kill | - | 213 |  | count |  |  |  |
| scenario.kill-mid-save | - | pass |  | result |  |  |  |
| crash.close_ms | 1000 | 123.3 |  | ms |  |  |  |
| scenario.kill-mid-close | - | pass |  | result |  |  |  |
| crash.import_rows_committed_before_kill | - | 5000 |  | rows |  |  |  |
| scenario.kill-mid-import | - | pass |  | result |  |  |  |
| crash.restart_after_power_loss | 1000 | 1029.9 |  | ms |  |  |  |
| scenario.power-loss | - | pass |  | result |  |  |  |
| pgkill.error_message | - | connexion requise |  | text |  |  |  |
| pgkill.ui_text | - | Radex Paie & RH POSTE LOCAL Espace de paie sécurisé Impossible d’ouvrir Radex Paie & RH vérification des comptes: failed to connect to `user=paiemaroc database=paiemaroc`: 127.0.0.1:59580 (127.0.0.1): |  | text |  |  |  |
| pgkill.recovers_without_restart | - | non |  | text |  |  |  |
| scenario.kill-postgres-autorecover | - | gap |  | result |  |  |  |
| scenario.kill-postgres-message | - | gap |  | result |  |  |  |
| scenario.kill-postgres-ui | - | gap |  | result |  |  |  |
| scenario.kill-postgres | - | pass |  | result |  |  |  |
| twoinstances.second_ready | 1000 | 399.6 |  | ms |  |  |  |
| scenario.two-instances | - | pass |  | result |  |  |  |
| schemalock.start_with_writer_busy | 1000 | 363.3 |  | ms |  |  |  |
| scenario.schema-lock | - | pass |  | result |  |  |  |
| diskfull.backup_error | - | création de la sauvegarde: open /Volumes/PaieE2EFull14520/sauvegarde.paiebak.tmp-214026.825599000: no space left on device |  | text |  |  |  |
| diskfull.pdf_error | - | écriture du fichier: open /Volumes/PaieE2EFull14520/bulletins.pdf: no space left on device |  | text |  |  |  |
| scenario.disk-full-message | - | gap |  | result |  |  |  |
| scenario.disk-full | - | pass |  | result |  |  |  |
| readonly.error | - | démarrage de la base PostgreSQL: mkdir /var/folders/4b/x_q48fhs6yq8__330lczr1540000gn/T/paie-e2e-run.eIYgf3/res-readonly/data/postgres: permission denied |  | text |  |  |  |
| readonly.ui_text | - | Radex Paie & RH POSTE LOCAL Espace de paie sécurisé Impossible d’ouvrir Radex Paie & RH démarrage de la base PostgreSQL: mkdir /var/folders/4b/x_q48fhs6yq8__330lczr1540000gn/T/paie-e2e-run.eIYgf3/res- |  | text |  |  |  |
| scenario.read-only | - | pass |  | result |  |  |  |
| relay.offline_queue | - | 20 |  | changes |  |  |  |
| relay.converge_after_outage | - | 7105.3 |  | ms |  |  |  |
| scenario.relay-down | - | pass |  | result |  |  |  |
| relay.converge_slow | - | 2061 |  | ms |  |  |  |
| scenario.relay-slow | - | pass |  | result |  |  |  |
| relay.converge_after_flapping | - | 36377.5 |  | ms |  |  |  |
| scenario.relay-flapping | - | pass |  | result |  |  |  |
| relay.converge_after_restart | - | 75689.7 |  | ms |  |  |  |
| scenario.relay-restart | - | pass |  | result |  |  |  |
| relay.converge_after_429 | - | 3078.2 |  | ms |  |  |  |
| relay.min_gap_after_429 | - | 3005 |  | ms |  |  |  |
| scenario.relay-429 | - | pass |  | result |  |  |  |
| update.garbage_state | - | error: manifeste de mise à jour non signé ou altéré |  | text |  |  |  |
| scenario.update-garbage | - | pass |  | result |  |  |  |
| update.http500_state | - | error: serveur de mises à jour: 500 Internal Server Error (stable/manifest.json) |  | text |  |  |  |
| scenario.update-500 | - | pass |  | result |  |  |  |
| update.down_state | - | error: serveur de mises à jour injoignable: Get "http://127.0.0.1:60028/stable/manifest.json": EOF |  | text |  |  |  |
| scenario.update-down | - | pass |  | result |  |  |  |
| update.binding_latency_during_hang | - | 12.5 |  | ms |  |  |  |
| update.state_after_17s_hang | - | checking |  | text |  |  |  |
| scenario.update-slow-timeout | - | gap |  | result |  |  |  |
| update.ui_status | - | Mises à jour Version installée : — · Dernière recherche : jamais © 2026 Radex. Tous droits réservés. · Licences tierces Disponible dans l’application bureau. Re |  | text |  |  |  |
| scenario.update-slow | - | pass |  | result |  |  |  |
| scenario.demo-hire-dates | - | gap |  | result |  |  |  |
| soak.actions | - | 2473 |  | count |  |  |  |
| soak.app_rss_growth | - | 0 |  | MB |  |  |  |
| soak.pg_rss_growth | - | 0 |  | MB |  |  |  |
| scenario.soak | - | pass |  | result |  |  |  |
