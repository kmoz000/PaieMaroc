package relaysync

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Employee documents (employee_document.save, schema version 3): one record
// per document id on the employee's site domain, last writer wins on its
// record clock « empdoc:<id> », Deleted as a tombstone. The content crosses the
// relay in blob.site_chunk slices (ChunkedChanges). The anti-entropy digest
// covers them (entity « empdoc »): a poste that skipped them while it ran an
// older version (unknown kinds are skipped, the cursor moves on) receives
// them from an up-to-date poste once it is updated too.

// EmployeeDocumentTarget is the part of *store.Store that applies employee
// documents. A Target without it records them as not applicable.
type EmployeeDocumentTarget interface {
	ApplyRemoteEmployeeDocument(ctx context.Context, doc store.EmployeeDocument) error
}

// applyEmployeeDocument applies employee_document.save: the author must cover
// the change's site and the site of the employee held here.
func (applier StoreApplier) applyEmployeeDocument(ctx context.Context, author Member, change Change) error {
	target, ok := applier.Target.(EmployeeDocumentTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	var doc store.EmployeeDocument
	if err := json.Unmarshal(change.Data, &doc); err != nil {
		return err
	}
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	if err := covers(change.Site); err != nil {
		return err
	}
	if employee, err := applier.Target.GetEmployee(ctx, doc.EmployeeID); err == nil {
		if err := covers(employee.SiteID); err != nil {
			return err
		}
	}
	return target.ApplyRemoteEmployeeDocument(ctx, doc)
}

// EmployeeDocumentChanges builds the changes that send one document: a
// single change, or blob.site_chunk slices when its content exceeds one
// event. site is the employee's site.
func EmployeeDocumentChanges(site string, doc store.EmployeeDocument) ([]Change, error) {
	return ChunkedChanges(KindEmployeeDocumentSave, site, doc)
}
