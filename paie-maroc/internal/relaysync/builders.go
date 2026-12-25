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

// blobChunkPayload bounds the inner-JSON bytes (base64) carried by one
// blob.chunk, so a marshalled chunk change stays under the 160 KiB event budget.
const blobChunkPayload = 96 << 10

// ChunkedChanges returns (kind, site, data) as a single change when it fits the
// event budget, or as a sequence of blob.chunk changes (each under budget) that
// the receiver reassembles into it. This is how a letterhead with a large logo,
// or a big template set, crosses the relay without hitting the per-event cap.
func ChunkedChanges(kind, site string, data any) ([]Change, error) {
	change, err := NewChange(kind, site, data)
	if err != nil {
		return nil, err
	}
	if len(change.Data) <= blobChunkPayload {
		return []Change{change}, nil
	}
	enc := B64(change.Data)
	blobID := B64(randomBytes(12))
	total := (len(enc) + blobChunkPayload - 1) / blobChunkPayload
	chunkKind := KindBlobChunk
	if !IsCommonKind(kind) {
		chunkKind = KindSiteBlobChunk // site data stays on its site's domain
	}
	chunks := make([]Change, 0, total)
	for seq := 0; seq < total; seq++ {
		start := seq * blobChunkPayload
		chunk, err := NewChange(chunkKind, site, BlobChunk{
			BlobID: blobID, Inner: kind, Site: normalizeSite(site),
			Seq: seq, Total: total, Data: enc[start:min(start+blobChunkPayload, len(enc))],
		})
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, chunk)
	}
	return chunks, nil
}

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

// PeriodCloseChangesV2 builds a month close for a v2 room (V2.4): the
// staged snapshots are split by the employee's site (one key domain each)
// and the close marker carries, per site, the count and digest of its
// snapshots, so an instance covering only some sites closes the month for
// those sites.
func PeriodCloseChangesV2(data store.PeriodCloseData) ([]Change, error) {
	closeID := B64(randomBytes(12))
	bySite := map[string]map[string]string{}
	for id, snapshot := range data.Snapshots {
		site := normalizeSite(store.SnapshotSite(snapshot))
		if bySite[site] == nil {
			bySite[site] = map[string]string{}
		}
		bySite[site][id] = snapshot
	}
	sites := make([]string, 0, len(bySite))
	for site := range bySite {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	var changes []Change
	manifest := map[string]store.SiteCloseDigest{}
	for _, site := range sites {
		snapshots := bySite[site]
		ids := make([]string, 0, len(snapshots))
		for id := range snapshots {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		chunk, size := map[string]string{}, 0
		flush := func() error {
			if len(chunk) == 0 {
				return nil
			}
			change, err := NewChange(KindPeriodSnapshots, site, PeriodSnapshots{CloseID: closeID, Period: data.Period, Snapshots: chunk})
			changes = append(changes, change)
			chunk, size = map[string]string{}, 0
			return err
		}
		for _, id := range ids {
			snapshot := snapshots[id]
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
		manifest[site] = store.SiteCloseDigest{Count: len(snapshots), Digest: store.SnapshotDigest(snapshots)}
	}
	marker, err := NewChange(KindPeriodClose, "*", PeriodCloseV2{CloseID: closeID, Period: data.Period, ClosedAt: data.ClosedAt, Sites: manifest})
	if err != nil {
		return nil, err
	}
	return append(changes, marker), nil
}
