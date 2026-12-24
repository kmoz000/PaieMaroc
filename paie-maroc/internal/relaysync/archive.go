package relaysync

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Closed months sent to the postes that join later (group seed and
// invitations): the frozen pays of each site travel gzip-compressed in
// period.archive changes of that site's domain (each under the per-event
// budget, batched like any change), then one period.archive_close marker
// carries, per site, the count and digest of the pays (as a v2
// period.close). The receiver stages them in relay_close_staging and closes
// the month for the sites it holds, unless the month is already closed there.

// archiveRawChunk bounds the uncompressed snapshot bytes of one archive
// change before compression (pay snapshots compress about tenfold).
const archiveRawChunk = 640 << 10

// archiveMaxInflated bounds the inflated size of one received archive change.
const archiveMaxInflated = 8 << 20

// PeriodArchive is the data of period.archive: part of a closed month's
// frozen pays of one site, base64 of the gzip of {employeeId: snapshotJSON}.
type PeriodArchive struct {
	CloseID string `json:"closeId"`
	Period  string `json:"period"`
	GZ      string `json:"gz"`
}

// ArchiveTarget closes a month received with period.archive_close.
type ArchiveTarget interface {
	ApplyPeriodArchive(ctx context.Context, closeID, period, closedAt string, sites map[string]store.SiteCloseDigest, covers func(site string) bool) (bool, error)
}

// PeriodArchiveChanges builds the archive of a closed month: compressed
// chunks per site, then the close marker (site "*", common domain).
func PeriodArchiveChanges(data store.PeriodCloseData) ([]Change, error) {
	if len(data.Snapshots) == 0 {
		return nil, nil
	}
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
		start, size := 0, 0
		for i, id := range ids {
			size += len(snapshots[id]) + len(id) + 8
			if size >= archiveRawChunk || i == len(ids)-1 {
				chunk, err := archiveChunks(closeID, data.Period, site, snapshots, ids[start:i+1])
				if err != nil {
					return nil, err
				}
				changes = append(changes, chunk...)
				start, size = i+1, 0
			}
		}
		manifest[site] = store.SiteCloseDigest{Count: len(snapshots), Digest: store.SnapshotDigest(snapshots)}
	}
	marker, err := NewChange(KindPeriodArchiveClose, "*", PeriodCloseV2{CloseID: closeID, Period: data.Period, ClosedAt: data.ClosedAt, Sites: manifest})
	if err != nil {
		return nil, err
	}
	return append(changes, marker), nil
}

// archiveChunks compresses ids into one change, halving the set until each
// part fits the per-event budget.
func archiveChunks(closeID, period, site string, snapshots map[string]string, ids []string) ([]Change, error) {
	part := make(map[string]string, len(ids))
	for _, id := range ids {
		part[id] = snapshots[id]
	}
	raw, err := json.Marshal(part)
	if err != nil {
		return nil, err
	}
	var packed bytes.Buffer
	writer, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	if _, err := writer.Write(raw); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	enc := B64(packed.Bytes())
	if len(enc) > blobChunkPayload {
		if len(ids) == 1 {
			return nil, fmt.Errorf("bulletin figé de %s trop volumineux pour la synchronisation", ids[0])
		}
		half := len(ids) / 2
		first, err := archiveChunks(closeID, period, site, snapshots, ids[:half])
		if err != nil {
			return nil, err
		}
		second, err := archiveChunks(closeID, period, site, snapshots, ids[half:])
		return append(first, second...), err
	}
	change, err := NewChange(KindPeriodArchive, site, PeriodArchive{CloseID: closeID, Period: period, GZ: enc})
	if err != nil {
		return nil, err
	}
	return []Change{change}, nil
}

// inflateArchive decodes the frozen pays of a period.archive change.
func inflateArchive(enc string) (map[string]string, error) {
	packed, err := UnB64(enc)
	if err != nil {
		return nil, err
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, archiveMaxInflated+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > archiveMaxInflated {
		return nil, errors.New("archive de mois clôturé trop volumineuse")
	}
	snapshots := map[string]string{}
	if err := json.Unmarshal(raw, &snapshots); err != nil {
		return nil, err
	}
	return snapshots, nil
}

// applyArchive stages a period.archive or applies a period.archive_close.
func (applier StoreApplier) applyArchive(ctx context.Context, author Member, change Change) error {
	extended, ok := applier.Target.(ExtendedTarget)
	archiveTarget, ok2 := applier.Target.(ArchiveTarget)
	if !ok || !ok2 {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	if change.Kind == KindPeriodArchive {
		site := normalizeSite(change.Site)
		if !SitesCover(author.Sites, site) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		var data PeriodArchive
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		snapshots, err := inflateArchive(data.GZ)
		if err != nil {
			return fmt.Errorf("archive du mois %s illisible: %w", data.Period, err)
		}
		for id, snapshot := range snapshots {
			if normalizeSite(store.SnapshotSite(snapshot)) != site {
				return fmt.Errorf("%w (bulletin %s hors du site %s)", errOutsideSites, id, site)
			}
		}
		return extended.StagePeriodSnapshots(ctx, data.CloseID, data.Period, snapshots)
	}
	if author.Sites != "*" {
		return errOutsideSites
	}
	var data PeriodCloseV2
	if err := json.Unmarshal(change.Data, &data); err != nil {
		return err
	}
	mine := "*"
	if applier.Sites != nil {
		mine = applier.Sites()
	}
	var done func(bool)
	if applier.ArchiveClosing != nil {
		var err error
		if done, err = applier.ArchiveClosing(ctx, data.Period, data.Sites); err != nil {
			return err
		}
	}
	applied, err := archiveTarget.ApplyPeriodArchive(store.WithCloserModel(ctx, change.SV), data.CloseID, data.Period, data.ClosedAt, data.Sites,
		func(site string) bool { return SitesCover(mine, site) })
	if done != nil {
		done(applied && err == nil)
	}
	return err
}
