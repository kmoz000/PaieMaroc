package main

import (
	"context"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
)

// discoverRunning keeps network scans single-flight.
var discoverRunning atomic.Bool

// DiscoverAttendanceDevices scans the local network (the private /24 networks
// of this computer) for ZKTeco terminals on port 4370 and returns those that
// answer the ZKTeco handshake, with serial number and model when they give them.
// Read-only on the terminals; one scan at a time; at most 20 seconds.
func (app *App) DiscoverAttendanceDevices() ([]attendance.DiscoveredDevice, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	if !discoverRunning.CompareAndSwap(false, true) {
		return nil, errors.New("une recherche de pointeuses est déjà en cours")
	}
	defer discoverRunning.Store(false)
	hosts, port, overridden := discoverScanOverride()
	if !overridden {
		var err error
		if hosts, err = attendance.LocalScanTargets(); err != nil {
			return nil, err
		}
		port = attendance.DefaultZKPort
	}
	if len(hosts) == 0 {
		return nil, errors.New("aucun réseau local détecté : branchez l’ordinateur au réseau des pointeuses")
	}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	started := time.Now()
	found := attendance.Discover(ctx, hosts, port, nil)
	log.Printf("pointeuses: recherche sur %d adresses, %d trouvée(s) en %s", len(hosts), len(found), time.Since(started).Round(time.Millisecond))
	if found == nil {
		found = []attendance.DiscoveredDevice{}
	}
	return found, nil
}
