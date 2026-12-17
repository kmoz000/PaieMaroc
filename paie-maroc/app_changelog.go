package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Modifications view (Paramètres › Modifications).
//
// SOURCES
// -------
// The primary source is the decoded change log (store/change_log.go,
// table change_log): one row per change applied here from another clone
// (written by relaysync.StoreApplier after a successful apply, with the chain
// seq and the event's UTC time) and one row per change this clone emitted
// (written by relayEmit*, bulk emissions aggregated per kind and site). Each
// row carries only the kind, the site, the entity id, the author kid/label,
// the UTC time and a short summary — never the change data (salaries, CIN,
// RIB, …). Retention is bounded (store.ChangeLogRetention rows).
//
// On the first page two older sources are added:
//
//   - relay_outbox (store.RelayOutbox) — this clone's changes still waiting to
//     be sent, aggregated by kind and site ("pending", no timestamp);
//   - user_admin_audit (store.ListUserAdminAudit) — the account-administration
//     log (issued/applied commands with their outcome), shown to the main
//     (owner) instance only, as before.

// ChangeLogFilter narrows the modifications list. Fields match the generated
// Wails model (all present); empty strings and a zero Limit mean "no filter".
type ChangeLogFilter struct {
	// Kind is a case-insensitive substring match on the row kind
	// (e.g. "employee.save", "user.reset").
	Kind string `json:"kind"`
	// Site is a case-insensitive exact match; rows with no site (account
	// operations) are excluded when a site is given.
	Site string `json:"site"`
	// Author is a case-insensitive substring match on the author label / kid.
	Author string `json:"author"`
	// Limit caps the rows returned (default 100, max 500).
	Limit int `json:"limit"`
	// Cursor pages the change log: pass the ID of the last row of the previous
	// page ("" = first page). Pending and account rows appear on the first
	// page only.
	Cursor string `json:"cursor"`
}

// ChangeLogRow is one line of the modifications view.
type ChangeLogRow struct {
	// ID is the change-log row id (the next page's cursor); 0 for pending and
	// account rows.
	ID int64 `json:"id"`
	// Seq is the relay chain sequence of a change applied from another clone;
	// 0 for local, pending and account rows.
	Seq int64 `json:"seq"`
	// Source is where the row came from: "remote" (applied from another
	// clone), "local" (emitted here), "pending" (this clone's outbox, not yet
	// sent) or "account" (account-admin audit fallback).
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Site   string `json:"site"`
	// EntityID is the id of the changed record when known (matricule, talent
	// id, period, …).
	EntityID string `json:"entityId"`
	// Author is the author kid when known ("" for account-admin audit, which
	// exposes only a label). AuthorLabel is the human-readable author.
	Author      string `json:"author"`
	AuthorLabel string `json:"authorLabel"`
	// At is an RFC3339 UTC timestamp, or "" when the source has none (pending).
	At      string `json:"at"`
	Summary string `json:"summary"`
}

// ListChangeLog returns the decoded cross-clone change log (changes applied here from other clones and changes emitted here), newest first, filtered by kind/site/author and paged by cursor (the ID of the previous page's last row); the first page also lists this clone's changes still waiting to be sent. Metadata only, never payroll data. Read-only. Administrators only.
func (app *App) ListChangeLog(filter ChangeLogFilter) ([]ChangeLogRow, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var before int64
	if cursor := strings.TrimSpace(filter.Cursor); cursor != "" {
		parsed, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("curseur invalide: %q", cursor)
		}
		before = parsed
	}
	firstPage := before == 0

	entries, err := app.store.ListChangeLogEntries(app.ctx, store.ChangeLogFilter{
		Kind: filter.Kind, Site: filter.Site, Author: filter.Author, Before: before, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	logged := make([]ChangeLogRow, 0, len(entries))
	for _, entry := range entries {
		logged = append(logged, ChangeLogRow{
			ID: entry.ID, Seq: entry.Seq, Source: entry.Origin, Kind: entry.Kind, Site: entry.Site,
			EntityID: entry.EntityID, Author: entry.AuthorKid, AuthorLabel: entry.AuthorLabel,
			At: entry.At, Summary: entry.Summary,
		})
	}
	if !firstPage {
		return logged, nil
	}

	var extra []ChangeLogRow
	pending, err := app.changeLogPending()
	if err != nil {
		return nil, err
	}
	extra = append(extra, pending...)
	audit, err := app.changeLogAccountAudit()
	if err != nil {
		return nil, err
	}
	extra = append(extra, audit...)
	extra = filterChangeLogRows(extra, filter)
	// Newest first: an empty timestamp (a current, unsent change) sorts ahead
	// of any dated row. Stable so same-timestamp rows keep source order.
	sort.SliceStable(extra, func(i, j int) bool {
		return changeLogAfter(extra[i].At, extra[j].At)
	})
	// Non-nil: an empty log is [] for the UI and MCP, never null.
	rows := append(make([]ChangeLogRow, 0, len(extra)+len(logged)), extra...)
	rows = append(rows, logged...)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

// changeLogPending aggregates this clone's unsent changes by kind and site.
func (app *App) changeLogPending() ([]ChangeLogRow, error) {
	status := app.relayStatus()
	room := strings.TrimSpace(status.Room)
	if room == "" {
		return nil, nil
	}
	outbox, err := app.store.RelayOutbox(app.ctx, room, 500)
	if err != nil {
		return nil, err
	}
	type pendingKey struct{ kind, site string }
	counts := map[pendingKey]int{}
	order := []pendingKey{}
	for _, item := range outbox {
		var change relaysync.Change
		if json.Unmarshal(item.Change, &change) != nil {
			continue
		}
		key := pendingKey{strings.TrimSpace(change.Kind), changeLogSite(change)}
		if _, seen := counts[key]; !seen {
			order = append(order, key)
		}
		counts[key]++
	}
	self := strings.TrimSpace(status.Kid)
	rows := make([]ChangeLogRow, 0, len(order))
	for _, key := range order {
		rows = append(rows, ChangeLogRow{
			Source:      "pending",
			Kind:        key.kind,
			Site:        key.site,
			Author:      self,
			AuthorLabel: strings.TrimSpace(status.Label),
			Summary:     fmt.Sprintf("%d modification(s) locale(s) en attente d'envoi au groupe", counts[key]),
		})
	}
	return rows, nil
}

// changeLogAccountAudit is the account-administration audit, served (like
// RelayUserDirectory) only to the main (owner) instance.
func (app *App) changeLogAccountAudit() ([]ChangeLogRow, error) {
	if _, _, _, err := app.requireMainAdmin(); err != nil {
		return nil, nil
	}
	audit, err := app.store.ListUserAdminAudit(app.ctx, 500)
	if err != nil {
		return nil, err
	}
	rows := make([]ChangeLogRow, 0, len(audit))
	for _, entry := range audit {
		rows = append(rows, ChangeLogRow{
			Source:      "account",
			Kind:        "user." + strings.TrimSpace(entry.Op),
			AuthorLabel: strings.TrimSpace(entry.AuthorLabel),
			At:          changeLogUTC(entry.CreatedAt),
			Summary:     changeLogAuditSummary(entry),
		})
	}
	return rows, nil
}

// filterChangeLogRows applies the kind/site/author filter to rows that do not
// come from the change-log table (which filters in SQL).
func filterChangeLogRows(rows []ChangeLogRow, filter ChangeLogFilter) []ChangeLogRow {
	kindNeedle := strings.ToLower(strings.TrimSpace(filter.Kind))
	authorNeedle := strings.ToLower(strings.TrimSpace(filter.Author))
	siteWant := strings.ToUpper(strings.TrimSpace(filter.Site))
	filtered := rows[:0]
	for _, row := range rows {
		if kindNeedle != "" && !strings.Contains(strings.ToLower(row.Kind), kindNeedle) {
			continue
		}
		if authorNeedle != "" &&
			!strings.Contains(strings.ToLower(row.AuthorLabel), authorNeedle) &&
			!strings.Contains(strings.ToLower(row.Author), authorNeedle) {
			continue
		}
		if siteWant != "" && strings.ToUpper(row.Site) != siteWant {
			continue
		}
		filtered = append(filtered, row)
	}
	return filtered
}

// changeLogSite renders the site of a pending change: "*" for company-wide
// (common) kinds, the uppercased site otherwise ("" defaults to SITE-01).
func changeLogSite(change relaysync.Change) string {
	if relaysync.IsCommonKind(change.Kind) {
		return "*"
	}
	site := strings.ToUpper(strings.TrimSpace(change.Site))
	if site == "" || site == "*" {
		return "SITE-01"
	}
	return site
}

// changeLogAfter reports whether a sorts before b in newest-first order; an
// empty timestamp is treated as the newest (a pending, not-yet-sent change).
func changeLogAfter(a, b string) bool {
	if a == b {
		return false
	}
	if a == "" {
		return true
	}
	if b == "" {
		return false
	}
	return a > b // RFC3339 UTC is lexically ordered
}

// changeLogUTC normalises a stored timestamp to RFC3339 UTC. Stored *_at values
// use paie_now() "YYYY-MM-DD HH:MM:SS" in UTC; it also tolerates RFC3339 input.
func changeLogUTC(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if ts, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.UTC().Format(time.RFC3339)
	}
	return raw
}

// changeLogAuditSummary builds a non-secret one-line summary of an account
// command (no password, no payroll value ever flows through the audit).
func changeLogAuditSummary(entry store.UserAdminAuditEntry) string {
	origin := "Commande appliquée"
	if entry.Origin == "issued" {
		origin = "Commande émise"
	}
	target := strings.TrimSpace(entry.TargetLabel)
	if target == "" {
		target = strings.TrimSpace(entry.Username)
	}
	parts := []string{origin}
	if op := strings.TrimSpace(entry.Op); op != "" {
		parts = append(parts, op)
	}
	if target != "" {
		parts = append(parts, target)
	}
	if status := strings.TrimSpace(entry.Status); status != "" {
		parts = append(parts, "["+status+"]")
	}
	return strings.Join(parts, " · ")
}
