package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The allowlist keeps the newest statement per device: an older one
// arriving late (sync replay) does not undo a revocation.
func TestRelayDevicesNewestWins(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	authorized := store.RelayDevice{DeviceID: "7KMEVY23YD02", Kid: "k1", Role: "paie", Sites: "*", Kind: "clone", Status: "authorized", At: 10, By: "o"}
	revoked := authorized
	revoked.Status, revoked.At = "revoked", 20
	for _, device := range []store.RelayDevice{authorized, revoked, authorized} {
		if err := database.SaveRelayDevice(ctx, device); err != nil {
			t.Fatal(err)
		}
	}
	list, err := database.ListRelayDevices(ctx)
	if err != nil || len(list) != 1 || list[0].Status != "revoked" || list[0].At != 20 {
		t.Fatalf("allowlist %+v %v", list, err)
	}
}
