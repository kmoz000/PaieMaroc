package relaysync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// TalentTarget is the part of *store.Store that applies talents and their
// onboarding checklists (talent.*, talent_onboarding.*). A Target without it
// records those changes as not applicable.
type TalentTarget interface {
	GetTalent(ctx context.Context, id string) (talents.Talent, error)
	ApplyRemoteTalent(ctx context.Context, talent talents.Talent, writer, self store.SyncWriter) (bool, error)
	ApplyRemoteTalentDelete(ctx context.Context, id string, writer, self store.SyncWriter) (bool, error)
	ApplyRemoteTalentOnboarding(ctx context.Context, onboarding talents.Onboarding, writer, self store.SyncWriter) (bool, error)
	ApplyRemoteTalentOnboardingDelete(ctx context.Context, talentID string, writer, self store.SyncWriter) (bool, error)
}

// TalentDelete is the data of talent.delete and talent_onboarding.delete: the
// id and the origin UTC time of the deletion (paie_now() text or RFC3339).
type TalentDelete struct {
	ID string `json:"id"`
	At string `json:"at"`
}

// WriterRank is the tie-break rank of an installation: the main site first,
// then its clones, then branches (lower wins). A protocol-1 owner is the main.
func WriterRank(kind, role string) int {
	switch kind {
	case InstallMain:
		return 0
	case InstallClone:
		return 1
	case InstallBranch:
		return 2
	}
	if role == RoleOwner {
		return 0
	}
	return 3
}

func memberWriter(member Member) store.SyncWriter {
	return store.SyncWriter{Rank: WriterRank(member.Kind, member.Role), Kid: member.Kid}
}

// selfWriter is this installation's writer identity (the default writer of a
// row last saved locally).
func (applier StoreApplier) selfWriter() store.SyncWriter {
	if applier.SelfMember != nil {
		return memberWriter(applier.SelfMember())
	}
	if applier.Self != nil {
		return store.SyncWriter{Rank: 3, Kid: applier.Self()}
	}
	return store.SyncWriter{Rank: 3}
}

// applyTalent handles talent.save, talent.delete, talent_onboarding.save and
// talent_onboarding.delete. Sites come from the data and the local rows: the
// author must cover the talent's new site and its stored site.
func (applier StoreApplier) applyTalent(ctx context.Context, author Member, change Change) error {
	target, ok := applier.Target.(TalentTarget)
	if !ok {
		return fmt.Errorf("type de modification non pris en charge: %s", change.Kind)
	}
	covers := func(site string) error {
		if !SitesCover(author.Sites, normalizeSite(site)) {
			return fmt.Errorf("%w (%s)", errOutsideSites, site)
		}
		return nil
	}
	writer, self := memberWriter(author), applier.selfWriter()
	switch change.Kind {
	case KindTalentSave:
		var talent talents.Talent
		if err := json.Unmarshal(change.Data, &talent); err != nil {
			return err
		}
		if err := covers(talent.SiteID); err != nil {
			return err
		}
		if stored, err := target.GetTalent(ctx, talent.ID); err == nil {
			if err := covers(stored.SiteID); err != nil {
				return err
			}
		}
		_, err := target.ApplyRemoteTalent(ctx, talent, writer, self)
		return err
	case KindTalentDelete:
		var data TalentDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		stored, err := target.GetTalent(ctx, data.ID)
		if err == nil {
			if err := covers(stored.SiteID); err != nil {
				return err
			}
			// Sent on the old site's domain when a talent moves: only a copy still
			// on that site goes (same rule as employee.delete).
			if change.Site != "" && normalizeSite(stored.SiteID) != normalizeSite(change.Site) {
				return nil
			}
		}
		writer.At = data.At
		_, err = target.ApplyRemoteTalentDelete(ctx, data.ID, writer, self)
		return err
	case KindTalentOnboardingSave:
		var onboarding talents.Onboarding
		if err := json.Unmarshal(change.Data, &onboarding); err != nil {
			return err
		}
		if err := applier.talentSiteCovered(ctx, target, covers, onboarding.TalentID, change.Site); err != nil {
			return err
		}
		_, err := target.ApplyRemoteTalentOnboarding(ctx, onboarding, writer, self)
		return err
	case KindTalentOnboardingDelete:
		var data TalentDelete
		if err := json.Unmarshal(change.Data, &data); err != nil {
			return err
		}
		if err := applier.talentSiteCovered(ctx, target, covers, data.ID, change.Site); err != nil {
			return err
		}
		writer.At = data.At
		_, err := target.ApplyRemoteTalentOnboardingDelete(ctx, data.ID, writer, self)
		return err
	}
	return fmt.Errorf("type de modification inconnu: %s", change.Kind)
}

// talentSiteCovered checks an onboarding change against its talent's local
// site; an unknown talent falls back to the change's site.
func (applier StoreApplier) talentSiteCovered(ctx context.Context, target TalentTarget, covers func(string) error, talentID, site string) error {
	if stored, err := target.GetTalent(ctx, talentID); err == nil {
		return covers(stored.SiteID)
	}
	return covers(site)
}

func isTalentKind(kind string) bool {
	return kind == KindTalentSave || kind == KindTalentDelete ||
		kind == KindTalentOnboardingSave || kind == KindTalentOnboardingDelete
}

// ---------------------------------------------------------------- change log

// ChangeJournal records decoded change metadata (store.RecordChangeLog).
type ChangeJournal interface {
	RecordChangeLog(ctx context.Context, entry store.ChangeLogEntry) error
}

type eventMetaKey struct{}

type eventMeta struct {
	seq int64
	ts  int64 // Unix milliseconds
}

// withEventMeta attaches the chain position of the event being applied, so the
// applier's change log carries its seq and time.
func withEventMeta(ctx context.Context, event Event) context.Context {
	return context.WithValue(ctx, eventMetaKey{}, eventMeta{seq: event.Seq, ts: event.TS})
}

// DescribeChange returns the entity id and a short human summary of a change.
// Only identifiers are ever decoded from the data — never salaries, CIN, RIB,
// names or any other payload field — so the result is safe for the change log.
func DescribeChange(change Change) (entityID, summary string) {
	var ids struct {
		ID         string `json:"id"`
		TalentID   string `json:"talentId"`
		Period     string `json:"period"`
		SiteID     string `json:"siteId"`
		Month      string `json:"month"`
		EmployeeID string `json:"employeeId"`
		SyncID     string `json:"syncId"`
		Employee   struct {
			ID string `json:"id"`
		} `json:"employee"`
		Punch struct {
			SyncID string `json:"syncId"`
		} `json:"punch"`
	}
	// Arrays (templates set, ...) and blobs simply leave every id empty.
	_ = json.Unmarshal(change.Data, &ids)
	clean := func(value string) string {
		value = strings.TrimSpace(value)
		if len(value) > 64 {
			value = value[:64]
		}
		return value
	}
	switch change.Kind {
	case KindSettingsSave:
		return "", "Paramètres société enregistrés"
	case KindSiteSave:
		return clean(ids.ID), "Site " + clean(ids.ID) + " enregistré"
	case KindSiteDelete:
		return clean(ids.ID), "Site " + clean(ids.ID) + " supprimé"
	case KindEmployeeSave:
		return clean(ids.ID), "Fiche salarié " + clean(ids.ID) + " enregistrée"
	case KindEmployeeDelete:
		return clean(ids.ID), "Salarié " + clean(ids.ID) + " supprimé"
	case KindPeriodCreate:
		return clean(ids.Period), "Période " + clean(ids.Period) + " créée"
	case KindPeriodEmployeeSave:
		return clean(ids.Employee.ID), "Paie " + clean(ids.Period) + " du salarié " + clean(ids.Employee.ID) + " modifiée"
	case KindPeriodEmployeeRemove:
		return clean(ids.EmployeeID), "Salarié " + clean(ids.EmployeeID) + " retiré de " + clean(ids.Period)
	case KindNavetteSave:
		return clean(ids.Month), "Navette " + clean(ids.Month) + " du site " + clean(ids.SiteID) + " modifiée"
	case KindPeriodSnapshots:
		return clean(ids.Period), "Bulletins figés de " + clean(ids.Period) + " transmis"
	case KindPeriodClose:
		return clean(ids.Period), "Période " + clean(ids.Period) + " clôturée"
	case KindPeriodReopen:
		return clean(ids.Period), "Période " + clean(ids.Period) + " rouverte"
	case KindPeriodDelete:
		return clean(ids.Period), "Période " + clean(ids.Period) + " supprimée"
	case KindLeaveSave:
		return clean(ids.SyncID), "Congé du salarié " + clean(ids.EmployeeID) + " enregistré"
	case KindLeaveDelete:
		return clean(ids.SyncID), "Congé supprimé"
	case KindPunchBatch:
		return "", "Pointages transmis"
	case KindPunchCorrect:
		return clean(ids.Punch.SyncID), "Pointage corrigé"
	case KindUserDirectory:
		return "", "Annuaire des comptes publié"
	case KindUserCommand:
		return "", "Commande d'administration des comptes"
	case KindMatriculeScheme:
		return "", "Numérotation des matricules modifiée"
	case KindInstallationCode:
		return "", "Code d'installation déclaré"
	case KindLetterheadSave:
		return "", "En-tête des documents modifié"
	case KindDocTemplatesSave:
		return "", "Modèles de documents modifiés"
	case KindDocTemplateSave:
		var data DocTemplateData
		_ = json.Unmarshal(change.Data, &data)
		return clean(data.ID), "Modèle de document " + clean(data.ID) + " modifié"
	case KindSiteIdentitySave:
		return clean(ids.SiteID), "Identité du site " + clean(ids.SiteID) + " modifiée"
	case KindTalentSave:
		return clean(ids.ID), "Talent " + clean(ids.ID) + " enregistré"
	case KindTalentDelete:
		return clean(ids.ID), "Talent " + clean(ids.ID) + " supprimé"
	case KindTalentOnboardingSave:
		return clean(ids.TalentID), "Onboarding du talent " + clean(ids.TalentID) + " modifié"
	case KindTalentOnboardingDelete:
		return clean(ids.ID), "Onboarding du talent " + clean(ids.ID) + " supprimé"
	case KindReminderMarkSave:
		return clean(ids.EmployeeID), "Rappel annuel du salarié " + clean(ids.EmployeeID) + " mis à jour"
	case KindEmployeeDocumentSave:
		var doc struct {
			ID         string `json:"id"`
			EmployeeID string `json:"employeeId"`
			Deleted    bool   `json:"deleted"`
		}
		_ = json.Unmarshal(change.Data, &doc)
		if doc.Deleted {
			return clean(doc.ID), "Document du salarié " + clean(doc.EmployeeID) + " supprimé"
		}
		return clean(doc.ID), "Document du salarié " + clean(doc.EmployeeID) + " enregistré"
	}
	return "", "Modification " + change.Kind
}

// ChangeLogSite is the site shown for a change: "*" for common kinds, the
// change's site otherwise.
func ChangeLogSite(change Change) string {
	if IsCommonKind(change.Kind) {
		return DomainCommon
	}
	return normalizeSite(change.Site)
}

// JournaledKind reports whether a change kind is recorded in the change log:
// every kind but the slices of a chunked change and the account directory
// (republished routinely, it is a status broadcast, not a modification).
func JournaledKind(kind string) bool {
	return kind != "" && !IsChunkKind(kind) && kind != KindUserDirectory
}

// recordApplied writes the change-log row of a remote change applied here.
// Own events (applied back in chain order) were already logged at emit time.
// A journal failure never fails the apply.
func (applier StoreApplier) recordApplied(ctx context.Context, author Member, change Change) {
	if applier.Journal == nil || !JournaledKind(change.Kind) {
		return
	}
	if applier.Self != nil && author.Kid != "" && author.Kid == applier.Self() {
		return
	}
	meta, _ := ctx.Value(eventMetaKey{}).(eventMeta)
	entityID, summary := DescribeChange(change)
	at := ""
	if meta.ts > 0 {
		at = fmt.Sprint(meta.ts)
	}
	_ = applier.Journal.RecordChangeLog(ctx, store.ChangeLogEntry{
		Seq: meta.seq, Origin: store.ChangeLogRemote, Kind: change.Kind, EntityID: entityID,
		Site: ChangeLogSite(change), AuthorKid: author.Kid, AuthorLabel: author.Label, At: at, Summary: summary,
	})
}
