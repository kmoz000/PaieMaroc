package relaysync

import (
	"sort"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// snapshotChunk bounds the snapshot bytes of one period.snapshots change
// (an outbox item must stay under the engine's 160 KiB event budget).
const snapshotChunk = 96 << 10

// punchChunk is the number of punches per punch.batch change (~150 B each).
const punchChunk = 400

// PeriodCloseChanges builds the staged snapshots and the close marker of a
// closed month, so every instance freezes exactly the same pays.
func PeriodCloseChanges(data store.PeriodCloseData) ([]Change, error) {
	closeID := B64(randomBytes(12))
	ids := make([]string, 0, len(data.Snapshots))
	for id := range data.Snapshots {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var changes []Change
	chunk, size := map[string]string{}, 0
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		change, err := NewChange(KindPeriodSnapshots, "*", PeriodSnapshots{CloseID: closeID, Period: data.Period, Snapshots: chunk})
		changes = append(changes, change)
		chunk, size = map[string]string{}, 0
		return err
	}
	for _, id := range ids {
		snapshot := data.Snapshots[id]
		if size > 0 && size+len(snapshot)+len(id) > snapshotChunk {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		chunk[id] = snapshot
		size += len(snapshot) + len(id) + 8
	}
	if err := flush(); err != nil {
		return nil, err
	}
	marker, err := NewChange(KindPeriodClose, "*", PeriodClose{
		CloseID: closeID, Period: data.Period, ClosedAt: data.ClosedAt, Count: len(data.Snapshots), Digest: store.SnapshotDigest(data.Snapshots),
	})
	if err != nil {
		return nil, err
	}
	return append(changes, marker), nil
}

// PunchChanges groups punches by their employee's site into punch.batch
// changes. Unlinked punches stay local (they carry no site and are linked
// per device on each instance).
func PunchChanges(punches []store.PunchSync) ([]Change, error) {
	bySite := map[string][]store.PunchSync{}
	var order []string
	for _, punch := range punches {
		if punch.EmployeeID == "" {
			continue
		}
		site := normalizeSite(punch.SiteID)
		if _, seen := bySite[site]; !seen {
			order = append(order, site)
		}
		bySite[site] = append(bySite[site], punch)
	}
	var changes []Change
	for _, site := range order {
		list := bySite[site]
		for start := 0; start < len(list); start += punchChunk {
			change, err := NewChange(KindPunchBatch, site, PunchBatch{Punches: list[start:min(start+punchChunk, len(list))]})
			if err != nil {
				return nil, err
			}
			changes = append(changes, change)
		}
	}
	return changes, nil
}
