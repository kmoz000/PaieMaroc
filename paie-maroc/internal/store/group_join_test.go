package store

import "testing"

func TestPlanJoinSites(t *testing.T) {
	local := []JoinSiteCount{{ID: "SITE-01", Name: "Siège", Employees: 5}, {ID: "SITE-02", Name: "Agadir", Employees: 2}, {ID: "SITE-07", Name: "Fès", Employees: 1}}
	group := []string{"SITE-01", "SITE-02", "SITE-03"}
	to := func(remaps []JoinSiteRemap) map[string]string {
		out := map[string]string{}
		for _, remap := range remaps {
			out[remap.From] = remap.To
		}
		return out
	}

	// All sites: colliding ids take the next free SITE-NN, a free one is kept.
	remaps, err := PlanJoinSites(local, group, "*", "SITE-01", "", "Agence Tanger")
	if err != nil {
		t.Fatal(err)
	}
	got := to(remaps)
	if got["SITE-01"] != "SITE-08" || got["SITE-02"] != "SITE-09" || got["SITE-07"] != "SITE-07" || remaps[0].Name != "Agence Tanger" {
		t.Fatalf("all sites: %+v", remaps)
	}
	// A chosen target id the group already has is never merged into.
	remaps, _ = PlanJoinSites(local, group, "*", "SITE-01", "SITE-03", "")
	if to(remaps)["SITE-01"] == "SITE-03" {
		t.Fatalf("target collided with a group site: %+v", remaps)
	}
	// A free chosen target is used.
	remaps, _ = PlanJoinSites(local, group, "*", "SITE-01", "TANGER", "")
	if to(remaps)["SITE-01"] != "TANGER" {
		t.Fatalf("free target ignored: %+v", remaps)
	}

	// Branch claim: everything collapses into the claimed site (existing in the group).
	remaps, err = PlanJoinSites(local, group, "SITE-03", "SITE-01", "SITE-09", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, remap := range remaps {
		if remap.To != "SITE-03" || !remap.Existing {
			t.Fatalf("branch: %+v", remaps)
		}
	}
	// Unknown claim: refused.
	if _, err := PlanJoinSites(local, group, "", "SITE-01", "", ""); err == nil {
		t.Fatal("empty claim accepted")
	}
}

func TestNormalizeJoinSiteID(t *testing.T) {
	if id, err := NormalizeJoinSiteID(" site-04 "); err != nil || id != "SITE-04" {
		t.Fatalf("%q %v", id, err)
	}
	for _, bad := range []string{"*", "ALL", "a b", "SITE/1"} {
		if _, err := NormalizeJoinSiteID(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}
