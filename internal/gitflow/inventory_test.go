package gitflow

import "testing"

func TestParseTrackGone(t *testing.T) {
	tests := []struct {
		value  string
		ahead  int
		behind int
		gone   bool
	}{
		{value: ""},
		{value: "[ahead 2]", ahead: 2},
		{value: "[behind 3]", behind: 3},
		{value: "[ahead 2, behind 1]", ahead: 2, behind: 1},
		{value: "[gone]", gone: true},
	}
	for _, test := range tests {
		ahead, behind, gone := parseTrack(test.value)
		if ahead != test.ahead || behind != test.behind || gone != test.gone {
			t.Errorf("parseTrack(%q) = %d, %d, %t; want %d, %d, %t",
				test.value, ahead, behind, gone, test.ahead, test.behind, test.gone)
		}
	}
}

func TestFetchPruneMarksGoneUpstream(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	// Delete the branch straight from the bare remote so the local
	// remote-tracking ref stays stale until the fetch prunes it.
	git(t, fx.remote, "update-ref", "-d", "refs/heads/feature")
	result, err := fx.engine.Fetch(ctx, fx.main, true)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !containsString(result.RemovedRefs, "origin/feature") {
		t.Errorf("removed refs = %v, want origin/feature; output = %s", result.RemovedRefs, result.Output)
	}

	inventory, err := fx.engine.Inventory(ctx, fx.main)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	branches := map[string]Branch{}
	for _, branch := range inventory.Branches {
		branches[branch.Name] = branch
	}
	feature, ok := branches["feature"]
	if !ok {
		t.Fatal("inventory has no feature branch")
	}
	if !feature.UpstreamGone {
		t.Errorf("feature upstream gone = false, want true; branch = %+v", feature)
	}
	if feature.Ahead != 0 || feature.Behind != 0 {
		t.Errorf("feature ahead/behind = %d/%d, want 0/0", feature.Ahead, feature.Behind)
	}
	if _, ok := branches["origin/feature"]; ok {
		t.Error("origin/feature must be pruned from the inventory")
	}
}
