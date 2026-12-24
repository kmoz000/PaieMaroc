package store

import (
	"context"
	"fmt"
	"strings"
)

// Postes authorised by device ID (relay sync V3.11): the group's allowlist,
// synchronised so every admin of the main site sees and manages it.

var relayDeviceSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS relay_devices (
		device_id TEXT PRIMARY KEY,
		kid TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL DEFAULT '',
		sites TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT '',
		label TEXT NOT NULL DEFAULT '',
		os TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'authorized',
		at_ms BIGINT NOT NULL DEFAULT 0,
		by_kid TEXT NOT NULL DEFAULT ''
	)`,
}

// RelayDevice is one authorised (or revoked) poste.
type RelayDevice struct {
	DeviceID string `json:"deviceId"`
	Kid      string `json:"kid"`
	Role     string `json:"role"`
	Sites    string `json:"sites"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	OS       string `json:"os"`
	Status   string `json:"status"` // authorized, revoked
	At       int64  `json:"at"`
	By       string `json:"by"`
}

// SaveRelayDevice records an authorisation or a revocation (the newest by
// at wins). Writes: INSERT/UPDATE relay_devices.
func (store *Store) SaveRelayDevice(ctx context.Context, device RelayDevice) error {
	_, err := store.q().ExecContext(ctx, `INSERT INTO relay_devices (device_id, kid, role, sites, kind, label, os, status, at_ms, by_kid)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (device_id) DO UPDATE SET kid = excluded.kid, role = excluded.role, sites = excluded.sites, kind = excluded.kind,
			label = excluded.label, os = excluded.os, status = excluded.status, at_ms = excluded.at_ms, by_kid = excluded.by_kid
		WHERE relay_devices.at_ms <= excluded.at_ms`,
		strings.TrimSpace(device.DeviceID), device.Kid, device.Role, device.Sites, device.Kind, device.Label, device.OS,
		device.Status, device.At, device.By)
	if err != nil {
		return fmt.Errorf("postes autorisés: %w", err)
	}
	return nil
}

// ListRelayDevices returns the authorised and revoked postes, newest first.
func (store *Store) ListRelayDevices(ctx context.Context) ([]RelayDevice, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT device_id, kid, role, sites, kind, label, os, status, at_ms, by_kid
		FROM relay_devices ORDER BY at_ms DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RelayDevice{}
	for rows.Next() {
		var d RelayDevice
		if err := rows.Scan(&d.DeviceID, &d.Kid, &d.Role, &d.Sites, &d.Kind, &d.Label, &d.OS, &d.Status, &d.At, &d.By); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
