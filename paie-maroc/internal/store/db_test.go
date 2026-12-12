package store

import "testing"

func TestRebindPlaceholders(t *testing.T) {
	cases := map[string]string{
		`SELECT 1`:                            `SELECT 1`,
		`a = ? AND b = ?`:                     `a = $1 AND b = $2`,
		`VALUES (?1, ?2, ?15) SET x = ?15`:    `VALUES ($1, $2, $15) SET x = $15`,
		`WHERE note = '?' AND id = ?`:         `WHERE note = '?' AND id = $1`,
		`WHERE note = 'it''s ?' AND "q?" = ?`: `WHERE note = 'it''s ?' AND "q?" = $1`,
		"-- why?\nSELECT ?":                   "-- why?\nSELECT $1",
		`/* ? */ SELECT ?`:                    `/* ? */ SELECT $1`,
		`AS $$ SELECT '?' $$; SELECT ?`:       `AS $$ SELECT '?' $$; SELECT $1`,
		`SELECT $1, ?`:                        `SELECT $1, $1`,
	}
	for input, want := range cases {
		if got := rebind(input); got != want {
			t.Errorf("rebind(%q) = %q, want %q", input, got, want)
		}
	}
}
