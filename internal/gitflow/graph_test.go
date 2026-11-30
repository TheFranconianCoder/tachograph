package gitflow

import (
	"fmt"
	"testing"
)

func TestComputeLanesCapsRailWidth(t *testing.T) {
	commits := make([]GraphCommit, 24)
	for index := range commits {
		commits[index] = GraphCommit{Hash: fmt.Sprintf("commit-%02d", index)}
	}
	for index := range commits {
		parents := []string{}
		if index+1 < len(commits) {
			parents = append(parents, commits[index+1].Hash)
		}
		if index+4 < len(commits) {
			// A parent from a different branch that stays pending for several
			// rows keeps one lane open per row.
			parents = append(parents, fmt.Sprintf("pending-%02d", index))
		}
		commits[index].Parents = parents
	}

	if !computeLanes(commits) {
		t.Fatal("computeLanes did not report a compressed rail")
	}
	for _, commit := range commits {
		if commit.Lane < 0 || commit.Lane >= graphLaneLimit {
			t.Fatalf("commit %s lane = %d, want 0..%d", commit.Hash, commit.Lane, graphLaneLimit-1)
		}
		for _, lane := range commit.ParentLanes {
			if lane < 0 || lane >= graphLaneLimit {
				t.Fatalf("commit %s parent lane = %d, want 0..%d", commit.Hash, lane, graphLaneLimit-1)
			}
		}
		for _, lane := range commit.Occupied {
			if lane < 0 || lane >= graphLaneLimit {
				t.Fatalf("commit %s occupied lane = %d, want 0..%d", commit.Hash, lane, graphLaneLimit-1)
			}
		}
	}
}
