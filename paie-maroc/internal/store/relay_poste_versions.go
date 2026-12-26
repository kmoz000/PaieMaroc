package store

import "context"

// relayPostesKey stores what this poste knows of its sync group's postes:
// the member list last read from the relay and the data-model version each
// poste announced (verify.poste_hello signal). It gates features older postes
// cannot hold (hourly pay). Local only: never synchronised.
const relayPostesKey = "relay.postes"

// RelayPoste is one member of the sync group as last seen here.
type RelayPoste struct {
	Kid    string `json:"kid"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

// RelayPosteVersion is the data-model version a poste announced.
type RelayPosteVersion struct {
	SV     int    `json:"sv"`
	App    string `json:"app,omitempty"`
	SeenAt int64  `json:"seenAt"`
}

// RelayPostes is the group view kept for the version gate.
type RelayPostes struct {
	Room      string                       `json:"room"`
	Members   []RelayPoste                 `json:"members"`
	MembersAt int64                        `json:"membersAt"`
	Versions  map[string]RelayPosteVersion `json:"versions"`
}

// RelayPostes reads the group view (empty when never recorded).
func (store *Store) RelayPostes(ctx context.Context) (RelayPostes, error) {
	var postes RelayPostes
	if _, err := store.getSetting(ctx, relayPostesKey, &postes); err != nil {
		return RelayPostes{}, err
	}
	if postes.Versions == nil {
		postes.Versions = map[string]RelayPosteVersion{}
	}
	return postes, nil
}

// SaveRelayPostes writes the group view. Writes: app_settings (relay.postes).
func (store *Store) SaveRelayPostes(ctx context.Context, postes RelayPostes) error {
	return store.setSetting(ctx, relayPostesKey, postes)
}

type hourlyRefusalKey struct{}

// WithHourlyRefusal makes a CSV import refuse every hourly row with message
// (hourly pay blocked by an older poste of the sync group); "" allows them.
func WithHourlyRefusal(ctx context.Context, message string) context.Context {
	return context.WithValue(ctx, hourlyRefusalKey{}, message)
}

// hourlyRefusal is the import's refusal of hourly rows ("" none).
func hourlyRefusal(ctx context.Context) string {
	message, _ := ctx.Value(hourlyRefusalKey{}).(string)
	return message
}

type dailyRefusalKey struct{}

// WithDailyRefusal makes a CSV import refuse every daily row with message
// (daily pay, model v4, blocked by an older poste of the sync group), and
// keeps new fiches on today's default rest day (Sunday) instead of « Aucun »;
// "" allows both.
func WithDailyRefusal(ctx context.Context, message string) context.Context {
	return context.WithValue(ctx, dailyRefusalKey{}, message)
}

// dailyRefusal is the import's refusal of daily rows ("" none).
func dailyRefusal(ctx context.Context) string {
	message, _ := ctx.Value(dailyRefusalKey{}).(string)
	return message
}

// HourlyEmployees lists the matricules of the employees paid by the hour
// (fiche), limited to sites when given. Reads: employees.
func (store *Store) HourlyEmployees(ctx context.Context, sites []string) ([]string, error) {
	return store.profileFlagEmployees(ctx, sites, `%"hourlyPaid":true%`)
}

// profileFlagEmployees lists the matricules whose profile matches pattern
// (LIKE), limited to sites when given. Reads: employees.
func (store *Store) profileFlagEmployees(ctx context.Context, sites []string, pattern string) ([]string, error) {
	query := `SELECT id, site_id FROM employees WHERE profile_json LIKE ? ORDER BY id`
	rows, err := store.q().QueryContext(ctx, query, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	allowed := map[string]bool{}
	for _, site := range sites {
		allowed[site] = true
	}
	ids := []string{}
	for rows.Next() {
		var id, site string
		if err := rows.Scan(&id, &site); err != nil {
			return nil, err
		}
		if sites == nil || allowed[site] {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

type halfDayRefusalKey struct{}

// WithHalfDayRefusal makes a navette save (grid, CSV import, MCP) refuse
// every new half-day cell with message (half days blocked by an older poste
// of the sync group); a cell already holding the same code is kept. ""
// allows them.
func WithHalfDayRefusal(ctx context.Context, message string) context.Context {
	return context.WithValue(ctx, halfDayRefusalKey{}, message)
}

func halfDayRefusal(ctx context.Context) string {
	message, _ := ctx.Value(halfDayRefusalKey{}).(string)
	return message
}

// HalfDayEmployees lists the matricules with half-day navette cells in a
// month not closed yet, limited to sites when given. Reads: navette_entries,
// payroll_periods.
func (store *Store) HalfDayEmployees(ctx context.Context, sites []string) ([]string, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT DISTINCT n.employee_id, n.site_id FROM navette_entries n
		WHERE n.code IN ('P/ABS', 'P/CGE', 'P/CGS', 'P/MAL')
		  AND NOT EXISTS (SELECT 1 FROM payroll_periods p WHERE p.period = n.month AND p.status <> ?)
		ORDER BY n.employee_id`, PeriodDraft)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	allowed := map[string]bool{}
	for _, site := range sites {
		allowed[site] = true
	}
	ids := []string{}
	for rows.Next() {
		var id, site string
		if err := rows.Scan(&id, &site); err != nil {
			return nil, err
		}
		if (sites == nil || allowed[site]) && (len(ids) == 0 || ids[len(ids)-1] != id) {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}
