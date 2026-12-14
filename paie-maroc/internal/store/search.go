package store

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode"
)

// Global search (command palette): employees by name, matricule, CIN or CNSS.
//
// Accents and case are folded by paie_fold (IMMUTABLE SQL, the only fold
// implementation: the query is folded by the same function). Names match by
// word prefix through a full-text GIN index ('simple' configuration, so no
// stemming); matricule, CIN and CNSS by prefix through btree indexes. No
// extension is needed. Typo tolerance (fuzzy ranking) is done by the client
// on the returned page.

// searchSchemaStatements are appended to the schema statements of prepare().
var searchSchemaStatements = []string{
	`CREATE OR REPLACE FUNCTION paie_fold(value text) RETURNS text
		LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
		SELECT lower(translate(coalesce(value, ''),
			'ÀÁÂÃÄÅàáâãäåÇçÈÉÊËèéêëÌÍÎÏìíîïÑñÒÓÔÕÖòóôõöÙÚÛÜùúûüÝýÿŒœÆæ’''-',
			'AAAAAAaaaaaaCcEEEEeeeeIIIIiiiiNnOOOOOoooooUUUUuuuuYyyOoAa   '))
		$$`,
	`CREATE INDEX IF NOT EXISTS employees_search_words_idx ON employees
		USING gin (to_tsvector('simple', paie_fold(first_name || ' ' || last_name || ' ' || job_title)))`,
	`CREATE INDEX IF NOT EXISTS employees_search_id_idx ON employees (paie_fold(id) text_pattern_ops)`,
	`CREATE INDEX IF NOT EXISTS employees_search_cin_idx ON employees (upper(cin) text_pattern_ops)`,
	`CREATE INDEX IF NOT EXISTS employees_search_cnss_idx ON employees (cnss text_pattern_ops)`,
	// Foreign identity document (passport, carte de séjour) and the
	// descriptive fields (ville, catégorie, centre de coût) live in
	// profile_json: expression indexes over paie_profile (store.go).
	`CREATE INDEX IF NOT EXISTS employees_search_doc_idx ON employees
		((coalesce(paie_profile(profile_json)->>'idDocNumber', '')) text_pattern_ops)`,
	`CREATE INDEX IF NOT EXISTS employees_search_profile_idx ON employees
		USING gin (to_tsvector('simple', paie_fold(coalesce(paie_profile(profile_json)->>'city', '') || ' ' ||
			coalesce(paie_profile(profile_json)->>'category', '') || ' ' || coalesce(paie_profile(profile_json)->>'costCenter', ''))))`,
}

// SearchHit is one employee found by the global search. It never carries
// identity numbers: the palette shows the name, matricule, job and site.
type SearchHit struct {
	ID        string `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	JobTitle  string `json:"jobTitle"`
	SiteID    string `json:"siteId"`
}

// SearchPage is a page of hits; NextCursor is empty on the last page.
type SearchPage struct {
	Items      []SearchHit `json:"items"`
	NextCursor string      `json:"nextCursor"`
}

// SearchOptions scopes a search.
type SearchOptions struct {
	// Sites the user may see (nil = all, empty = none).
	Sites []string
	// Site selected in the header ("" or "ALL" = every allowed site); it only narrows Sites.
	SiteFilter string
	// MatchIdentifiers allows matching on CIN and CNSS (users who may read them).
	MatchIdentifiers bool
	Cursor           string
	Limit            int
}

const maxSearchTokens = 6

// searchTokens splits a query into letter/digit words (tsquery-safe).
func searchTokens(query string) []string {
	words := strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > maxSearchTokens {
		words = words[:maxSearchTokens]
	}
	for i, word := range words {
		if len([]rune(word)) > 40 {
			words[i] = string([]rune(word)[:40])
		}
	}
	return words
}

func likePrefix(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value) + "%"
}

func encodeSearchCursor(sortKey, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(sortKey + "\x00" + id))
}

func decodeSearchCursor(cursor string) (sortKey, id string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", false
	}
	sortKey, id, ok = strings.Cut(string(raw), "\x00")
	return sortKey, id, ok
}

// searchSQL builds the query; exposed to tests to check index use.
func searchSQL(query string, options SearchOptions) (string, []any, bool) {
	tokens := searchTokens(query)
	if len(tokens) == 0 {
		return "", nil, false
	}
	compact := strings.Join(tokens, "")
	var where []string
	var args []any
	terms := make([]string, len(tokens))
	for i, token := range tokens {
		terms[i] = token + ":*"
	}
	match := []string{`to_tsvector('simple', paie_fold(first_name || ' ' || last_name || ' ' || job_title)) @@ to_tsquery('simple', paie_fold(?))`}
	args = append(args, strings.Join(terms, " & "))
	// Ville, catégorie, centre de coût ("Casablanca", "cadre", "agence nord").
	match = append(match, `to_tsvector('simple', paie_fold(coalesce(paie_profile(profile_json)->>'city', '') || ' ' ||
			coalesce(paie_profile(profile_json)->>'category', '') || ' ' || coalesce(paie_profile(profile_json)->>'costCenter', ''))) @@ to_tsquery('simple', paie_fold(?))`)
	args = append(args, strings.Join(terms, " & "))
	// Matricule as typed (it may contain separators): "AT-00" matches AT-0018.
	match = append(match, `paie_fold(id) LIKE paie_fold(?) ESCAPE '\'`)
	args = append(args, likePrefix(strings.TrimSpace(query)))
	if options.MatchIdentifiers {
		match = append(match, `upper(cin) LIKE upper(?) ESCAPE '\'`, `cnss LIKE ? ESCAPE '\'`,
			`coalesce(paie_profile(profile_json)->>'idDocNumber', '') LIKE ? ESCAPE '\'`)
		args = append(args, likePrefix(compact), likePrefix(compact), strings.ToUpper(likePrefix(compact)))
	}
	where = append(where, "("+strings.Join(match, " OR ")+")")
	siteSQL, siteArgs := siteClause("site_id", options.Sites)
	sql := `SELECT id, first_name, last_name, job_title, site_id, paie_fold(last_name || ' ' || first_name) AS sort_key
		FROM employees WHERE ` + strings.Join(where, " AND ") + siteSQL
	args = append(args, siteArgs...)
	if filter := strings.TrimSpace(options.SiteFilter); filter != "" && filter != "ALL" {
		sql += ` AND site_id = ?`
		args = append(args, filter)
	}
	if sortKey, id, ok := decodeSearchCursor(options.Cursor); ok {
		sql += ` AND (paie_fold(last_name || ' ' || first_name) COLLATE "C", id COLLATE "C") > (?, ?)`
		args = append(args, sortKey, id)
	}
	// Byte order: deterministic whatever the database collation (keyset cursor).
	sql += ` ORDER BY paie_fold(last_name || ' ' || first_name) COLLATE "C", id COLLATE "C" LIMIT ?`
	args = append(args, options.Limit+1)
	return sql, args, true
}

// SearchEmployees finds employees for the global search, in name order.
func (store *Store) SearchEmployees(ctx context.Context, query string, options SearchOptions) (SearchPage, error) {
	if options.Limit <= 0 || options.Limit > 50 {
		options.Limit = 20
	}
	page := SearchPage{Items: []SearchHit{}}
	sql, args, ok := searchSQL(query, options)
	if !ok {
		return page, nil
	}
	rows, err := store.db.QueryContext(ctx, sql, args...)
	if err != nil {
		return page, fmt.Errorf("recherche salariés: %w", err)
	}
	defer rows.Close()
	var lastKey string
	for rows.Next() {
		var hit SearchHit
		var sortKey string
		if err := rows.Scan(&hit.ID, &hit.FirstName, &hit.LastName, &hit.JobTitle, &hit.SiteID, &sortKey); err != nil {
			return page, fmt.Errorf("recherche salariés: %w", err)
		}
		if len(page.Items) == options.Limit {
			last := page.Items[len(page.Items)-1]
			page.NextCursor = encodeSearchCursor(lastKey, last.ID)
			break
		}
		page.Items = append(page.Items, hit)
		lastKey = sortKey
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("recherche salariés: %w", err)
	}
	return page, nil
}
