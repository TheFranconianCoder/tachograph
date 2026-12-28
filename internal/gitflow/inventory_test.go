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

func TestPorcelainModified(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{line: ""},
		{line: "# branch.head main"},
		{line: "? untracked.txt"},
		{line: "! ignored.log"},
		{line: "1 .M N... 100644 100644 100644 abc def tracked.txt", want: true},
		{line: "2 .R N... 100644 100644 100644 abc def R100 renamed.txt\told.txt", want: true},
		{line: "u UU N... 100644 100644 100644 100644 abc def ghi conflict.txt", want: true},
		{line: "xunknown", want: false},
	}
	for _, test := range tests {
		if got := porcelainModified(test.line); got != test.want {
			t.Errorf("porcelainModified(%q) = %t, want %t", test.line, got, test.want)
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

func TestInventoryMainAheadClearsAfterMerge(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	inventory, err := fx.engine.Inventory(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	feature, ok := branchByName(inventory, "feature")
	if !ok {
		t.Fatal("inventory has no feature branch")
	}
	if feature.MainAhead != 1 {
		t.Fatalf("feature main ahead = %d, want 1", feature.MainAhead)
	}

	git(t, fx.feature, "merge", "--no-ff", "main", "-m", "merge main")

	inventory, err = fx.engine.Inventory(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Inventory after merge: %v", err)
	}
	feature, ok = branchByName(inventory, "feature")
	if !ok {
		t.Fatal("inventory has no feature branch after merge")
	}
	if feature.MainAhead != 0 {
		t.Errorf("feature main ahead = %d, want 0 after merging main", feature.MainAhead)
	}
}

func branchByName(inventory Inventory, name string) (Branch, bool) {
	for _, branch := range inventory.Branches {
		if branch.Name == name && !branch.Remote {
			return branch, true
		}
	}

	return Branch{}, false
}

func TestSortBranchesByAgePinsMain(t *testing.T) {
	branches := []Branch{
		{Name: "older", Time: "2024-01-01T10:00:00Z"},
		{Name: "main", Main: true, Time: "2023-01-01T10:00:00Z"},
		{Name: "newest", Time: "2024-03-01T10:00:00Z"},
		{Name: "origin/newest", Remote: true, Time: "2024-03-01T10:00:00Z"},
		{Name: "middle", Time: "2024-02-01T10:00:00+02:00"},
	}
	sortBranchesByAge(branches)
	got := make([]string, 0, len(branches))
	for _, branch := range branches {
		got = append(got, branch.Name)
	}
	want := []string{"main", "newest", "origin/newest", "middle", "older"}
	if len(got) != len(want) {
		t.Fatalf("branch order = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("branch order = %v, want %v", got, want)
		}
	}
}

func TestSortWorktreesByAgePinsMain(t *testing.T) {
	worktrees := []WorktreeState{
		{Path: "/repo/older", Time: "2024-01-01T10:00:00Z"},
		{Path: "/repo/main", Time: "2023-01-01T10:00:00Z"},
		{Path: "/repo/newest", Time: "2024-03-01T10:00:00Z"},
		{Path: "/repo/middle", Time: "2024-02-01T10:00:00Z"},
	}
	sortWorktreesByAge(worktrees, "/repo/main")
	got := make([]string, 0, len(worktrees))
	for _, worktree := range worktrees {
		got = append(got, worktree.Path)
	}
	want := []string{"/repo/main", "/repo/newest", "/repo/middle", "/repo/older"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("worktree order = %v, want %v", got, want)
		}
	}
}
