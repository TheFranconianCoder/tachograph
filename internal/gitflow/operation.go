package gitflow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/snapshotgate"
)

// Operation states. A local stage or commit finishes before the UI asks for
// the next status frame; network operations in M3 use the same lifecycle.
const (
	OperationQueued     = "queued"
	OperationRunning    = "running"
	OperationSucceeded  = "succeeded"
	OperationFailed     = "failed"
	OperationRejected   = "rejected"
	OperationConflicted = "conflicted"
	OperationCancelled  = "cancelled"
)

const (
	operationHistoryLimit = 50
	defaultPreviewLimit   = 16 * 1024
	defaultDetailLimit    = 256 * 1024
)

// OperationOutput is the full captured output served on demand, with the flag
// that says whether the detail limit cut it off.
type OperationOutput struct {
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

// ManagerOptions configures the per-project operation runner.
type ManagerOptions struct {
	Gate *snapshotgate.Gate
	// PreviewLimit bounds the output embedded in every status frame.
	PreviewLimit int
	// DetailLimit bounds the full output served by DetailOutput.
	DetailLimit int
	OnChange    func()
	OnFinish    func(Operation)
}

// Manager serializes writes per project, bounds their output and publishes
// their state through the app's status stream.
type Manager struct {
	gate         *snapshotgate.Gate
	onChange     func()
	onFinish     func(Operation)
	previewLimit int
	detailLimit  int

	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	active     map[string]string
	operations map[string]*Operation
	order      []string
	cancels    map[string]context.CancelFunc
}

// NewManager creates a manager. OnChange is called for every state transition;
// OnFinish runs after the worktree gate has been released.
func NewManager(opts ManagerOptions) *Manager {
	previewLimit := opts.PreviewLimit
	if previewLimit <= 0 {
		previewLimit = defaultPreviewLimit
	}
	detailLimit := opts.DetailLimit
	if detailLimit <= 0 {
		detailLimit = defaultDetailLimit
	}
	if detailLimit < previewLimit {
		detailLimit = previewLimit
	}
	ctx, cancel := context.WithCancel(context.Background())

	return &Manager{
		gate:         opts.Gate,
		onChange:     opts.OnChange,
		onFinish:     opts.OnFinish,
		previewLimit: previewLimit,
		detailLimit:  detailLimit,
		ctx:          ctx,
		cancel:       cancel,
		active:       make(map[string]string),
		operations:   make(map[string]*Operation),
		order:        []string{},
		cancels:      make(map[string]context.CancelFunc),
	}
}

// Close cancels running operations. Their state becomes cancelled.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.cancel()
}

// Submit queues one operation for projectID. A second operation for the same
// project is rejected with ErrOperationBusy.
func (m *Manager) Submit(projectID, kind, worktree, message string, gated bool, run func(context.Context) (Result, error)) (Operation, error) {
	if m == nil {
		return Operation{}, errors.New("operation manager is not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return Operation{}, fmt.Errorf("%w: project is required", ErrInvalidInput)
	}
	if run == nil {
		return Operation{}, fmt.Errorf("%w: operation has no runner", ErrInvalidInput)
	}

	operation := &Operation{
		ID:       operationID(),
		Kind:     kind,
		Project:  projectID,
		Worktree: worktree,
		State:    OperationQueued,
		Message:  message,
	}

	m.mu.Lock()
	if active := m.active[projectID]; active != "" {
		m.mu.Unlock()

		return Operation{}, ErrOperationBusy
	}
	operationCtx, operationCancel := context.WithCancel(m.ctx)
	m.active[projectID] = operation.ID
	m.operations[operation.ID] = operation
	m.order = append(m.order, operation.ID)
	m.cancels[operation.ID] = operationCancel
	snapshot := *operation
	m.mu.Unlock()

	m.changed()
	go m.run(operationCtx, operation.ID, projectID, gated, run)

	return snapshot, nil
}

// Cancel stops one operation. Only a fetch may be cancelled once it is
// running; a queued operation of any kind may still be cancelled. Writes such
// as pull, push, commit and squash are not interruptible.
func (m *Manager) Cancel(id string) error {
	if m == nil {
		return ErrUnknownOperation
	}
	m.mu.Lock()
	operation, ok := m.operations[id]
	if !ok {
		m.mu.Unlock()

		return ErrUnknownOperation
	}
	switch operation.State {
	case OperationSucceeded, OperationFailed, OperationRejected, OperationConflicted, OperationCancelled:
		m.mu.Unlock()

		return ErrNotCancellable
	}
	if operation.State != OperationQueued && operation.Kind != "fetch" {
		m.mu.Unlock()

		return ErrNotCancellable
	}
	cancel := m.cancels[id]
	m.mu.Unlock()
	if cancel == nil {
		return ErrNotCancellable
	}
	cancel()

	return nil
}

// Operation returns one stored operation.
func (m *Manager) Operation(id string) (Operation, bool) {
	if m == nil {
		return Operation{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	operation, ok := m.operations[id]
	if !ok {
		return Operation{}, false
	}

	return *operation, true
}

// DetailOutput returns the full captured output for one operation and whether
// the detail limit truncated it. The status documents keep the small preview;
// this is only read when the user opens the details.
func (m *Manager) DetailOutput(id string) (OperationOutput, bool) {
	if m == nil {
		return OperationOutput{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	operation, ok := m.operations[id]
	if !ok {
		return OperationOutput{}, false
	}

	return OperationOutput{Output: operation.FullOutput, Truncated: operation.OutputTruncated}, true
}

// Snapshot returns the newest operations, oldest first.
func (m *Manager) Snapshot() []Operation {
	if m == nil {
		return []Operation{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	start := 0
	if len(m.order) > operationHistoryLimit {
		start = len(m.order) - operationHistoryLimit
	}
	ids := append([]string(nil), m.order[start:]...)
	included := make(map[string]bool, len(ids))
	for _, id := range ids {
		included[id] = true
	}
	for _, id := range m.active {
		if !included[id] {
			ids = append(ids, id)
		}
	}
	operations := make([]Operation, 0, len(ids))
	for _, id := range ids {
		if operation, ok := m.operations[id]; ok {
			operations = append(operations, *operation)
		}
	}

	return operations
}

func (m *Manager) run(ctx context.Context, id, projectID string, gated bool, run func(context.Context) (Result, error)) {
	m.update(id, func(operation *Operation) {
		operation.State = OperationRunning
		operation.StartedAt = time.Now().UTC().Format(time.RFC3339)
	})
	m.changed()

	var result Result
	var err error
	execute := func() error {
		result, err = run(ctx)

		return err
	}
	if gated {
		err = m.gate.Write(m.worktree(id), execute)
	} else {
		err = execute()
	}

	state := OperationSucceeded
	operationError := ""
	var conflicts []string
	switch {
	case err == nil:
	case errors.Is(err, context.Canceled), errors.Is(err, m.ctx.Err()):
		state = OperationCancelled
		operationError = "operation cancelled"
	case errors.Is(err, ErrSquashConflicts):
		state = OperationConflicted
		operationError = err.Error()
		var squashConflict *SquashConflictError
		if errors.As(err, &squashConflict) {
			conflicts = append(conflicts, squashConflict.Paths...)
		}
	case errors.Is(err, ErrMergeConflicts):
		state = OperationConflicted
		operationError = err.Error()
		var mergeConflict *MergeConflictError
		if errors.As(err, &mergeConflict) {
			conflicts = append(conflicts, mergeConflict.Paths...)
		}
	case errors.Is(err, ErrConflicts):
		state = OperationRejected
		operationError = err.Error()
		var conflict *ConflictError
		if errors.As(err, &conflict) {
			conflicts = append(conflicts, conflict.Paths...)
		}
	case errors.Is(err, ErrOperationPending), errors.Is(err, ErrDetachedHead),
		errors.Is(err, ErrEmptyMessage), errors.Is(err, ErrNoStagedChanges),
		errors.Is(err, ErrNothingToStage), errors.Is(err, ErrInvalidInput),
		errors.Is(err, ErrUnknownRef), errors.Is(err, ErrUnknownRepository),
		errors.Is(err, ErrFileNotInCommit), errors.Is(err, ErrFileNotInCompare),
		errors.Is(err, ErrTargetDirty), errors.Is(err, ErrNothingToSquash),
		errors.Is(err, ErrUnrelated), errors.Is(err, ErrNoPendingSquash),
		errors.Is(err, ErrTooFewCommits), errors.Is(err, ErrCombineNotTip),
		errors.Is(err, ErrCombineNotContiguous), errors.Is(err, ErrCombineNotOnBranch),
		errors.Is(err, ErrCombineMerge), errors.Is(err, ErrCombineRoot),
		errors.Is(err, ErrPublishedHistory), errors.Is(err, ErrNoRemotes),
		errors.Is(err, ErrUnknownRemote), errors.Is(err, ErrNoUpstream),
		errors.Is(err, ErrWorktreeDirty), errors.Is(err, ErrDiverged),
		errors.Is(err, ErrPushRejected), errors.Is(err, ErrPushHookRejected),
		errors.Is(err, ErrCommitReferenced),
		errors.Is(err, ErrOrphanNotDeletable), errors.Is(err, ErrNothingToAmend),
		errors.Is(err, ErrNotFastForward), errors.Is(err, ErrAlreadyUpToDate),
		errors.Is(err, ErrInvalidMergeMode), errors.Is(err, ErrTagExists),
		errors.Is(err, ErrInvalidTag), errors.Is(err, ErrTagRejected),
		errors.Is(err, ErrMainWorktree), errors.Is(err, ErrBranchCheckedOut),
		errors.Is(err, ErrBranchNotMerged), errors.Is(err, ErrTipChanged),
		errors.Is(err, ErrNotRevertable), errors.Is(err, ErrNotIgnorable),
		errors.Is(err, ErrNoCommit), errors.Is(err, ErrPatchChanged),
		errors.Is(err, ErrPatchUnsupported):
		state = OperationRejected
		operationError = err.Error()
	default:
		state = OperationFailed
		operationError = err.Error()
	}

	output := result.Output
	if operationError != "" {
		if output != "" {
			output += "\n"
		}
		output += operationError
	}
	redacted := redactCredentials(output)
	preview, _ := boundOutput(redacted, m.previewLimit)
	full, truncated := boundOutput(redacted, m.detailLimit)
	operationError = redactCredentials(operationError)

	m.mu.Lock()
	operation, ok := m.operations[id]
	if ok {
		operation.State = state
		operation.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		operation.Output = preview
		operation.FullOutput = full
		operation.OutputTruncated = truncated
		operation.Commit = result.Commit
		operation.Checkpoint = result.Checkpoint
		operation.Conflicts = conflicts
		operation.Removed = result.Removed
		operation.Branch = result.Branch
		operation.Upstream = result.Upstream
		operation.RemovedRefs = result.RemovedRefs
		operation.Ahead = result.Ahead
		operation.Behind = result.Behind
		operation.Message = chooseMessage(operation.Message, result)
		operation.Error = operationError
		operation.ExitCode = 0
		if state != OperationSucceeded {
			operation.ExitCode = 1
		}
		if m.active[projectID] == id {
			delete(m.active, projectID)
		}
		delete(m.cancels, id)
	}
	var finished Operation
	if ok {
		finished = *operation
	}
	m.mu.Unlock()

	m.changed()
	if ok && m.onFinish != nil {
		m.onFinish(finished)
	}
}

func (m *Manager) worktree(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if operation, ok := m.operations[id]; ok {
		return operation.Worktree
	}

	return ""
}

func (m *Manager) update(id string, apply func(*Operation)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if operation, ok := m.operations[id]; ok {
		apply(operation)
	}
}

func (m *Manager) changed() {
	if m.onChange != nil {
		m.onChange()
	}
}

func operationID() string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err == nil {
		return "op_" + hex.EncodeToString(buffer)
	}

	return fmt.Sprintf("op_%d", time.Now().UnixNano())
}

func boundOutput(output string, limit int) (string, bool) {
	if limit <= 0 || len(output) <= limit {
		return output, false
	}
	cut := strings.LastIndexByte(output[:limit], '\n')
	if cut <= 0 {
		cut = limit
	}

	return output[:cut] + "\n(output truncated)", true
}

// credentialPattern matches the userinfo part of a URL, which is where Git
// prints HTTPS tokens and SSH usernames. Operation output is stored and shown
// in the UI, so it must not retain them.
var credentialPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/@\s]+@`)

func redactCredentials(output string) string {
	if output == "" || !strings.Contains(output, "@") {
		return output
	}

	return credentialPattern.ReplaceAllString(output, "${1}***@")
}

func chooseMessage(message string, result Result) string {
	if strings.TrimSpace(message) != "" {
		return message
	}
	if result.State != "" {
		return result.State
	}

	return ""
}
