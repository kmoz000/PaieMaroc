package relaysync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// KindEmployeeRenumber carries one « Réordonner les matricules » of one site
// (store.RenumberOp): the whole old → new map, applied atomically and
// idempotently by every poste holding the site. Model v5: the app refuses
// it while a poste of the group has not announced version 5, so an older
// poste never receives it.
const KindEmployeeRenumber = "employee.renumber"

// EmployeeRenumber is the data of employee.renumber.
type EmployeeRenumber struct {
	ID      string               `json:"id"`
	Base    string               `json:"base"`
	ClockMS int64                `json:"clockMs"`
	Author  string               `json:"author"`
	Pairs   []store.RenumberPair `json:"pairs"`
	// Group and GroupPairs: a series shared by several sites (see
	// store.RenumberOp); written only by a poste covering every site.
	Group      string               `json:"group,omitempty"`
	GroupPairs []store.RenumberPair `json:"groupPairs,omitempty"`
}

func init() {
	kindScope[KindEmployeeRenumber] = ScopePayroll
	schemas[KindEmployeeRenumber] = schemaOf(func(data *EmployeeRenumber) error {
		if err := required("id", data.ID); err != nil {
			return err
		}
		if len(data.Pairs) == 0 {
			return &fieldError{field: "pairs", err: errRequired}
		}
		if data.ClockMS <= 0 {
			return &fieldError{field: "clockMs", err: errors.New("horloge manquante")}
		}
		olds, news := map[string]bool{}, map[string]bool{}
		for _, pair := range data.Pairs {
			if pair.Old == "" || pair.New == "" || pair.Old == pair.New || olds[pair.Old] || news[pair.New] {
				return &fieldError{field: "pairs", err: errors.New("correspondance invalide")}
			}
			olds[pair.Old], news[pair.New] = true, true
		}
		if (data.Group == "") != (len(data.GroupPairs) == 0) {
			return &fieldError{field: "groupPairs", err: errors.New("groupe incomplet")}
		}
		return nil
	})
}

// RenumberTarget applies renumbers and translates the matricules of changes
// written before one (implemented by *store.Store).
type RenumberTarget interface {
	ApplyRenumber(ctx context.Context, op store.RenumberOp) (store.RenumberOutcome, error)
	MapRenumberedID(ctx context.Context, site, from, id string) (string, bool, error)
	RenumberHead(ctx context.Context, site string) (string, error)
}

// RenumberHeadsState gives the renumber generation each site's changes are
// written under (implemented by StoreState).
type RenumberHeadsState interface {
	RenumberHeads(ctx context.Context) (map[string]string, error)
}

func (s StoreState) RenumberHeads(ctx context.Context) (map[string]string, error) {
	return s.Store.RenumberHeads(ctx)
}

// stampGeneration writes into each change the renumber generation of its
// site at the time it is queued (a renumber carries its base).
func stampGeneration(ctx context.Context, state StateStore, changes []Change) error {
	heads, ok := state.(RenumberHeadsState)
	if !ok {
		return nil
	}
	current, err := heads.RenumberHeads(ctx)
	if err != nil {
		return err
	}
	for i := range changes {
		if changes[i].Kind == KindEmployeeRenumber {
			var data EmployeeRenumber
			if json.Unmarshal(changes[i].Data, &data) == nil {
				changes[i].RG = data.Base
			}
			continue
		}
		if changes[i].RG == "" {
			changes[i].RG = current[normalizeSite(changes[i].Site)]
		}
	}
	return nil
}

// applyRenumber applies a received employee.renumber.
func (applier StoreApplier) applyRenumber(ctx context.Context, author Member, change Change) error {
	target, ok := applier.Target.(RenumberTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	if !SitesCover(author.Sites, normalizeSite(change.Site)) {
		return fmt.Errorf("%w (%s)", errOutsideSites, change.Site)
	}
	var data EmployeeRenumber
	if err := json.Unmarshal(change.Data, &data); err != nil {
		return err
	}
	// A series of several sites moves employees of every site at once.
	if data.Group != "" && author.Sites != "*" {
		return fmt.Errorf("%w (renumérotation commune à plusieurs sites)", errOutsideSites)
	}
	outcome, err := target.ApplyRenumber(ctx, store.RenumberOp{ID: data.ID, Site: normalizeSite(change.Site), Base: data.Base,
		ClockMS: data.ClockMS, Author: data.Author, Pairs: data.Pairs, Group: data.Group, GroupPairs: data.GroupPairs})
	if err != nil {
		return err
	}
	if outcome.Rejected {
		log.Printf("relaysync: renumérotation %s du site %s écartée (concurrente, une autre l'emporte)", data.ID, change.Site)
	}
	return nil
}

// errRenumberReassigned: refused, the matricule changed hands since.
var errRenumberReassigned = errors.New("matricule réattribué depuis par une renumérotation")

// remapRenumbered translates the matricules of a change written under an
// older renumber generation of its site into the current ones (inside the
// apply transaction). Employee references are the "employeeId" and
// "convertedEmployeeId" fields, the "id" of an "employee" record, and the
// "id" of employee.save / employee.delete. Frozen snapshots (month closes)
// keep their keys: the store links them to their person.
func (applier StoreApplier) remapRenumbered(ctx context.Context, change Change) (Change, error) {
	target, ok := applier.Target.(RenumberTarget)
	if !ok || change.Kind == KindEmployeeRenumber || IsChunkKind(change.Kind) ||
		change.Kind == KindPeriodSnapshots || change.Kind == KindPeriodClose {
		return change, nil
	}
	site := normalizeSite(change.Site)
	head, err := target.RenumberHead(ctx, site)
	if err != nil || head == change.RG {
		return change, err
	}
	decoder := json.NewDecoder(bytes.NewReader(change.Data))
	decoder.UseNumber()
	var tree any
	if err := decoder.Decode(&tree); err != nil {
		return change, nil // left to the kind's own decoding
	}
	changed := false
	mapID := func(value any) (any, error) {
		id, ok := value.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return value, nil
		}
		mapped, reassigned, err := target.MapRenumberedID(ctx, site, change.RG, id)
		if err != nil {
			return value, err
		}
		if reassigned {
			return value, fmt.Errorf("%w : %s", errRenumberReassigned, id)
		}
		if mapped != id {
			changed = true
		}
		return mapped, nil
	}
	var walk func(node any) error
	walk = func(node any) error {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				switch key {
				case "employeeId", "convertedEmployeeId":
					mapped, err := mapID(child)
					if err != nil {
						return err
					}
					value[key] = mapped
					continue
				case "employee":
					if record, ok := child.(map[string]any); ok {
						mapped, err := mapID(record["id"])
						if err != nil {
							return err
						}
						if record["id"] != nil {
							record["id"] = mapped
						}
					}
				}
				if err := walk(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range value {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if root, ok := tree.(map[string]any); ok && (change.Kind == KindEmployeeSave || change.Kind == KindEmployeeDelete) {
		mapped, err := mapID(root["id"])
		if err != nil {
			return change, err
		}
		if root["id"] != nil {
			root["id"] = mapped
		}
	}
	if err := walk(tree); err != nil {
		return change, err
	}
	if !changed {
		return change, nil
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		return change, err
	}
	log.Printf("relaysync: %s écrit avant la renumérotation %s du site %s : matricules repris sous les numéros actuels", change.Kind, head, site)
	change.Data = raw
	return change, nil
}

// renumberGenerationContext tells the store the generation a change was
// written under (staged closes link their frozen lines to the persons).
func renumberGenerationContext(ctx context.Context, change Change) context.Context {
	return store.WithChangeGeneration(ctx, normalizeSite(change.Site), change.RG)
}
