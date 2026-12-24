package relaysync

import (
	"testing"
)

// A branch admin's letterhead (company-wide config, site "*") reaches the
// main site and the other branches: CheckWrite lets it be published, so the
// receivers must not drop it on the author's site claim.
func TestBranchAdminLetterheadReachesEveryPoste(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	branch2 := admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-02")
	branch3 := admittedKind(t, owner, InstallBranch, RoleAdmin, "SITE-03")
	branch2.enqueue(t, change(t, KindLetterheadSave, "*", "letterhead", "En-tête Agadir"),
		change(t, KindDocTemplatesSave, "*", "templates", "Modèles Agadir"))
	branch2.sync(t)
	owner.sync(t)
	branch3.sync(t)
	for name, n := range map[string]*node{"siège": owner, "branche 3": branch3} {
		if got := n.value(KindLetterheadSave + "/letterhead"); got != "En-tête Agadir" {
			t.Errorf("%s: letterhead %q (status %+v)", name, got, n.engine.Status(t.Context()).LastError)
		}
		if got := n.value(KindDocTemplatesSave + "/templates"); got != "Modèles Agadir" {
			t.Errorf("%s: templates %q", name, got)
		}
	}
}
