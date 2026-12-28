package gitflow

import (
	"context"
	"fmt"
	"strings"
)

// graphFormat is the machine-readable commit record shared by the full and the
// incremental graph read.
const graphFormat = "%H%x00%P%x00%aI%x00%an%x00%D%x00%s%x00%G?%x00%GS"

// graphLaneLimit bounds the rendered rail. A project with many concurrent
// branches would otherwise widen the graph without limit; lanes beyond the
// limit share the rightmost lane and the response reports that it compressed.
const graphLaneLimit = 12

// GraphCommit is one row of the project commit graph.
type GraphCommit struct {
	Hash      string   `json:"hash"`
	Parents   []string `json:"parents"`
	Refs      []string `json:"refs,omitempty"`
	Subject   string   `json:"subject"`
	Author    string   `json:"author"`
	Time      string   `json:"time"`
	Signature string   `json:"signature,omitempty"`
	Signer    string   `json:"signer,omitempty"`
	Lane      int      `json:"lane"`
	// ParentLanes aligns with Parents and names the lane each parent edge
	// leaves on. The UI draws the connected rail from it.
	ParentLanes []int `json:"parentLanes,omitempty"`
	// Occupied lists the lanes that carry a line through this row, including
	// the commit's own lane. The UI draws a rail from it.
	Occupied []int `json:"occupied,omitempty"`
	// Deletable marks a stash tip or direct stash parent that no branch, remote
	// branch or tag contains.
	Deletable bool `json:"deletable,omitempty"`
}

// Graph is one window of the project graph over all refs.
type Graph struct {
	Refs    []string      `json:"refs"`
	Tags    []string      `json:"tags,omitempty"`
	Commits []GraphCommit `json:"commits"`
	Limit   int           `json:"limit"`
	Skip    int           `json:"skip"`
	HasMore bool          `json:"hasMore"`
	// Compressed reports that more concurrent lanes existed than the rail can
	// show; those lanes share the rightmost lane.
	Compressed bool `json:"compressed,omitempty"`
}

// Graph returns a structured window of commits over every ref. The full
// ordered history is cached per project, so a later call only reads commits
// that appeared after the previous ref tips. Lanes are computed for the
// returned window.
func (e *Engine) Graph(ctx context.Context, projectPath string, limit, skip int) (Graph, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return Graph{}, err
	}
	if project.MainWorktree == "" {
		return Graph{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	if limit <= 0 {
		limit = DefaultGraphLimit
	}
	if limit > maxGraphLimit {
		limit = maxGraphLimit
	}
	if skip < 0 {
		skip = 0
	}

	unlock := e.lockGraph(project.ID)
	defer unlock()

	refs, err := e.graphRefTip(ctx, project.MainWorktree)
	if err != nil {
		return Graph{}, err
	}
	if len(refs.Tips) == 0 {
		// An empty repository has no HEAD and no refs.
		return Graph{
			Refs:    []string{},
			Tags:    []string{},
			Commits: []GraphCommit{},
			Limit:   limit,
			Skip:    skip,
		}, nil
	}

	commits, err := e.refreshGraph(ctx, project, refs)
	if err != nil {
		return Graph{}, err
	}

	start := skip
	if start > len(commits) {
		start = len(commits)
	}
	end := start + limit
	if end > len(commits) {
		end = len(commits)
	}
	window := make([]GraphCommit, end-start)
	copy(window, commits[start:end])
	decorateWindow(window, refs.Decorations)
	compressed := computeLanes(window)
	e.markDeletableCommits(ctx, project.MainWorktree, window)

	return Graph{
		Refs:       refs.Refs,
		Tags:       refs.Tags,
		Commits:    window,
		Limit:      limit,
		Skip:       skip,
		HasMore:    end < len(commits),
		Compressed: compressed,
	}, nil
}

// decorateWindow replaces the stored ref chips with the current ref tips. A
// branch can appear, disappear or move without adding a commit.
func decorateWindow(commits []GraphCommit, decorations map[string][]string) {
	for index := range commits {
		refs := decorations[commits[index].Hash]
		if len(refs) == 0 {
			commits[index].Refs = nil

			continue
		}
		seen := make(map[string]bool, len(refs))
		chips := make([]string, 0, len(refs))
		for _, ref := range refs {
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			chips = append(chips, ref)
		}
		commits[index].Refs = chips
	}
}

// decorationRefs turns Git's %D output into chips. "tag: " is removed; the
// graph's Tags list still classifies it in the UI.
func decorationRefs(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	refs := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	for _, part := range strings.Split(value, ", ") {
		part = strings.TrimSpace(part)
		part = strings.TrimPrefix(part, "HEAD -> ")
		part = strings.TrimPrefix(part, "tag: ")
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		refs = append(refs, part)
	}

	return refs
}

// computeLanes assigns each commit a lane and reports the lanes that carry a
// line through the row. A lane holds the hash the graph expects next; a commit
// claims the lane that expects it or the first free lane. When more lanes are
// active than graphLaneLimit, every extra lane is folded into the rightmost
// lane and the function reports the compression.
func computeLanes(commits []GraphCommit) bool {
	lanes := []string{}
	for index := range commits {
		hash := commits[index].Hash
		lane := -1
		for candidate, expected := range lanes {
			if expected == hash {
				lane = candidate

				break
			}
		}
		if lane < 0 {
			lane = firstFreeLane(lanes)
			if lane == len(lanes) {
				lanes = append(lanes, "")
			}
		}
		commits[index].Lane = lane

		// Every lane that expected this commit is satisfied; a merge-style
		// duplicate must not leave a line hanging below the row.
		for candidate := range lanes {
			if lanes[candidate] == hash {
				lanes[candidate] = ""
			}
		}

		parentLanes := make([]int, 0, len(commits[index].Parents))
		for parentIndex, parent := range commits[index].Parents {
			if parentIndex == 0 {
				lanes[lane] = parent
				parentLanes = append(parentLanes, lane)

				continue
			}
			slot := firstFreeLane(lanes)
			if slot == len(lanes) {
				lanes = append(lanes, "")
			}
			lanes[slot] = parent
			parentLanes = append(parentLanes, slot)
		}
		commits[index].ParentLanes = parentLanes

		occupied := make([]int, 0, len(lanes))
		for candidate, expected := range lanes {
			if expected != "" {
				occupied = append(occupied, candidate)
			}
		}
		commits[index].Occupied = occupied

		for len(lanes) > 0 && lanes[len(lanes)-1] == "" {
			lanes = lanes[:len(lanes)-1]
		}
	}

	// Fold the raw lane numbers into the fixed rail width. The topology is
	// kept; only the horizontal position of extra lanes is shared.
	compressed := false
	for index := range commits {
		if commits[index].Lane >= graphLaneLimit {
			compressed = true
		}
		commits[index].Lane = clampLane(commits[index].Lane)
		for edge := range commits[index].ParentLanes {
			if commits[index].ParentLanes[edge] >= graphLaneLimit {
				compressed = true
			}
			commits[index].ParentLanes[edge] = clampLane(commits[index].ParentLanes[edge])
		}
		for edge := range commits[index].Occupied {
			if commits[index].Occupied[edge] >= graphLaneLimit {
				compressed = true
			}
			commits[index].Occupied[edge] = clampLane(commits[index].Occupied[edge])
		}
	}

	return compressed
}

func clampLane(lane int) int {
	if lane < 0 {
		return 0
	}
	if lane >= graphLaneLimit {
		return graphLaneLimit - 1
	}

	return lane
}

func firstFreeLane(lanes []string) int {
	for index, value := range lanes {
		if value == "" {
			return index
		}
	}

	return len(lanes)
}
