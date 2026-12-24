package store

import (
	"context"
	"fmt"
	"strings"
)

// Suggestion kinds: free-text values that repeat across records. Unique
// identifiers (CIN, CNSS, RIB, ICE, matricule…) and personal data (phone,
// e-mail, address) are deliberately absent.
const (
	SuggestJobTitle       = "jobTitle"
	SuggestDepartment     = "department"
	SuggestBankName       = "bankName"
	SuggestPayItemLabel   = "payItemLabel"
	SuggestLeaveNote      = "leaveNote"
	SuggestSignatoryName  = "signatoryName"
	SuggestSignatoryTitle = "signatoryTitle"
	SuggestCity           = "city"
	SuggestNationality    = "nationality"
	SuggestCategory       = "category"
	SuggestCostCenter     = "costCenter"
)

// suggestionSources maps each kind to a fixed query producing a column "v".
// Every source joins employees as "e" so results are restricted to the
// caller's sites. The kind is never interpolated into SQL.
var suggestionSources = map[string]string{
	SuggestJobTitle:   `SELECT e.job_title AS v FROM employees e WHERE TRUE`,
	SuggestDepartment: `SELECT (e.profile_json::jsonb)->>'department' AS v FROM employees e WHERE TRUE`,
	SuggestBankName:   `SELECT (e.profile_json::jsonb)->>'bankName' AS v FROM employees e WHERE TRUE`,

	SuggestCity:        `SELECT paie_profile(e.profile_json)->>'city' AS v FROM employees e WHERE TRUE`,
	SuggestNationality: `SELECT paie_profile(e.profile_json)->>'nationality' AS v FROM employees e WHERE TRUE`,
	SuggestCategory:    `SELECT paie_profile(e.profile_json)->>'category' AS v FROM employees e WHERE TRUE`,
	SuggestCostCenter:  `SELECT paie_profile(e.profile_json)->>'costCenter' AS v FROM employees e WHERE TRUE`,
	// Rubric labels of the last two years of payroll (bounded scan).
	SuggestPayItemLabel: `SELECT item->>'label' AS v FROM payroll_entries pe
		JOIN employees e ON e.id = pe.employee_id
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof((pe.variables_json::jsonb)->'items') = 'array'
			THEN (pe.variables_json::jsonb)->'items' ELSE '[]'::jsonb END) AS item
		WHERE pe.period >= to_char(now() - interval '24 months', 'YYYY-MM')`,
	SuggestLeaveNote: `SELECT l.note AS v FROM employee_leaves l JOIN employees e ON e.id = l.employee_id WHERE TRUE`,
	SuggestSignatoryName: `SELECT (h.input_json::jsonb)->>'signatoryName' AS v FROM hr_document_log h
		JOIN employees e ON e.id = h.employee_id WHERE h.input_json LIKE '{%'`,
	SuggestSignatoryTitle: `SELECT (h.input_json::jsonb)->>'signatoryTitle' AS v FROM hr_document_log h
		JOIN employees e ON e.id = h.employee_id WHERE h.input_json LIKE '{%'`,
}

// IsSuggestionKind reports whether kind is a known suggestion source.
func IsSuggestionKind(kind string) bool {
	_, ok := suggestionSources[kind]
	return ok
}

// likeEscaper escapes LIKE wildcards (shared with search.go's likePrefix).
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func escapeLike(value string) string {
	return likeEscaper.Replace(value)
}

// SuggestValues returns distinct values already used for kind, most frequent
// first, those starting with query before those merely containing it (case
// insensitive). Case variants are grouped under their most used spelling.
// sites restricts the source rows (nil = every site).
func (store *Store) SuggestValues(ctx context.Context, kind, query string, limit int, sites []string) ([]string, error) {
	source, ok := suggestionSources[kind]
	if !ok {
		return nil, fmt.Errorf("suggestions: type inconnu %q", kind)
	}
	if limit <= 0 || limit > 50 {
		limit = 8
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if len([]rune(query)) > 80 {
		query = string([]rune(query)[:80])
	}
	siteSQL, siteArgs := siteClause("e.site_id", sites)
	needle := escapeLike(query)
	sqlText := `SELECT mode() WITHIN GROUP (ORDER BY v) AS value
		FROM (SELECT btrim(v) AS v FROM (` + source + siteSQL + `) raw) s
		WHERE v IS NOT NULL AND v <> '' AND lower(v) LIKE ?
		GROUP BY lower(v)
		ORDER BY MAX(CASE WHEN lower(v) LIKE ? THEN 1 ELSE 0 END) DESC, COUNT(*) DESC, lower(v)
		LIMIT ?`
	args := append(append([]any{}, siteArgs...), "%"+needle+"%", needle+"%", limit)
	rows, err := store.q().QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("suggestions: %w", err)
	}
	defer rows.Close()
	values := make([]string, 0, limit)
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
