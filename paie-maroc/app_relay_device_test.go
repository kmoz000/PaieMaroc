package main

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/deviceid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

func deviceKeysOf(identity *relaysync.Identity) relaysync.MemberKeys {
	public := identity.Public()
	return relaysync.MemberKeys{SigPub: relaysync.B64(public.Sig), XPub: relaysync.B64(public.X), KEMPub: relaysync.B64(public.KEM)}
}

func TestDeviceRecordViewFingerprint(t *testing.T) {
	first, second := relaysync.NewIdentity(), relaysync.NewIdentity()
	record := relaysync.DeviceRecord{DeviceID: "0000000000000", Kid: first.Kid(), Keys: deviceKeysOf(first)}

	view := deviceRecordView(record)
	if want := deviceid.KeyFingerprint(relaysync.KeysHash(first.Public())); view.Fingerprint == "" || view.Fingerprint != want {
		t.Fatalf("pinned keys: fingerprint %q, want %q", view.Fingerprint, want)
	}

	// New keys (reinstall or impostor): the code shown is the one of the keys
	// the authorisation would pin, so it differs from the poste's old code.
	pending := deviceKeysOf(second)
	record.PendingKid, record.PendingKeys = second.Kid(), &pending
	view = deviceRecordView(record)
	if !view.NewKeys || view.Fingerprint != deviceid.KeyFingerprint(relaysync.KeysHash(second.Public())) {
		t.Fatalf("pending keys: %+v", view)
	}

	// A kid that does not match its signing key shows no code at all.
	record.PendingKid, record.PendingKeys = first.Kid(), &pending
	if view = deviceRecordView(record); view.Fingerprint != "" {
		t.Fatalf("mismatched kid: fingerprint %q", view.Fingerprint)
	}

	// A relay that keeps the signing key but swaps the encryption key shows
	// another code.
	swapped := deviceKeysOf(first)
	swapped.KEMPub = deviceKeysOf(second).KEMPub
	record = relaysync.DeviceRecord{DeviceID: "0000000000000", Kid: first.Kid(), Keys: swapped}
	if view = deviceRecordView(record); view.Fingerprint == "" || view.Fingerprint == deviceid.KeyFingerprint(relaysync.KeysHash(first.Public())) {
		t.Fatalf("swapped KEM key: fingerprint %q", view.Fingerprint)
	}
}
