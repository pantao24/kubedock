package dag

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type StepType string

const (
	StepTypeContainer   StepType = "container"
	StepTypeTest        StepType = "test"
	StepTypeLint        StepType = "lint"
	StepTypeScript      StepType = "script"
	StepTypeKanikoBuild StepType = "kaniko_build"
	StepTypeApproval    StepType = "approval"
	StepTypeK8sDeploy   StepType = "k8s_deploy"
)

type StepStatus string

const (
	StatusPending         StepStatus = "pending"
	StatusRunning         StepStatus = "running"
	StatusWaitingApproval StepStatus = "waiting_approval"
	StatusSucceeded       StepStatus = "succeeded"
	StatusFailed          StepStatus = "failed"
	StatusRejected        StepStatus = "rejected"
	StatusSkipped         StepStatus = "skipped"
	StatusCanceled        StepStatus = "canceled"
)

type StepDef struct {
	Key       string            `json:"key"`
	Name      string            `json:"name"`
	Type      StepType          `json:"type"`
	DependsOn []string          `json:"depends_on"`
	Commands  []string          `json:"commands,omitempty"`
	Config    map[string]string `json:"config,omitempty"`
}

type StepState struct {
	Key        string     `json:"key"`
	Name       string     `json:"name"`
	Type       StepType   `json:"type"`
	DependsOn  []string   `json:"depends_on"`
	Layer      int        `json:"layer"`
	Status     StepStatus `json:"status"`
	Error      string     `json:"error,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type ExecuteFunc func(ctx context.Context, step StepDef) error
type StateChangeFunc func(state StepState)

// Validate checks step uniqueness, missing dependencies, and detects cycles via Kahn's algorithm.
func Validate(steps []StepDef) error {
	if len(steps) == 0 {
		return errors.New("pipeline must contain at least one step")
	}

	byKey := make(map[string]StepDef, len(steps))
	inDegree := make(map[string]int, len(steps))
	dependents := make(map[string][]string, len(steps))

	for _, s := range steps {
		if s.Key == "" {
			return errors.New("step key cannot be empty")
		}
		if _, exists := byKey[s.Key]; exists {
			return fmt.Errorf("duplicate step key: %q", s.Key)
		}
		byKey[s.Key] = s
		inDegree[s.Key] = 0
	}

	for _, s := range steps {
		seenDep := make(map[string]struct{}, len(s.DependsOn))
		for _, dep := range s.DependsOn {
			if dep == s.Key {
				return fmt.Errorf("step %q cannot depend on itself", s.Key)
			}
			if _, ok := byKey[dep]; !ok {
				return fmt.Errorf("step %q depends on unknown step %q", s.Key, dep)
			}
			if _, dup := seenDep[dep]; dup {
				continue
			}
			seenDep[dep] = struct{}{}
			dependents[dep] = append(dependents[dep], s.Key)
			inDegree[s.Key]++
		}
	}

	queue := make([]string, 0, len(steps))
	for _, s := range steps {
		if inDegree[s.Key] == 0 {
			queue = append(queue, s.Key)
		}
	}

	visited := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range dependents[cur] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}

	if visited != len(steps) {
		return errors.New("cycle detected in pipeline DAG")
	}
	return nil
}

// ComputeLayers returns each step's topological layer index (0 = roots, max(dep.layer)+1 otherwise).
func ComputeLayers(steps []StepDef) (map[string]int, error) {
	if err := Validate(steps); err != nil {
		return nil, err
	}

	byKey := make(map[string]StepDef, len(steps))
	for _, s := range steps {
		byKey[s.Key] = s
	}

	memo := make(map[string]int, len(steps))
	var depth func(key string) int
	depth = func(key string) int {
		if v, ok := memo[key]; ok {
			return v
		}
		maxDep := -1
		for _, dep := range byKey[key].DependsOn {
			d := depth(dep)
			if d > maxDep {
				maxDep = d
			}
		}
		memo[key] = maxDep + 1
		return maxDep + 1
	}

	for _, s := range steps {
		depth(s.Key)
	}
	return memo, nil
}

type approvalGate struct {
	ch        chan approvalDecision
	submitted bool // guarded by Engine.mu
}

type approvalDecision struct {
	approved bool
	comment  string
}

// Engine executes a validated DAG with parallel scheduling, approval gates, failure skipping, and cancellation.
type Engine struct {
	steps          []StepDef
	layers         map[string]int
	maxConcurrency int
	execFn         ExecuteFunc
	onChange       StateChangeFunc

	mu        sync.Mutex
	states    map[string]*StepState
	approvals map[string]*approvalGate
	cancelRun context.CancelFunc
	firstErr  error
	failed    bool
	canceled  bool
	rejected  bool
}

func NewEngine(steps []StepDef, maxConcurrency int, execFn ExecuteFunc, onChange StateChangeFunc) (*Engine, error) {
	layers, err := ComputeLayers(steps)
	if err != nil {
		return nil, err
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 4
	}
	states := make(map[string]*StepState, len(steps))
	approvals := make(map[string]*approvalGate)
	for _, s := range steps {
		deps := append([]string(nil), s.DependsOn...)
		states[s.Key] = &StepState{
			Key:       s.Key,
			Name:      s.Name,
			Type:      s.Type,
			DependsOn: deps,
			Layer:     layers[s.Key],
			Status:    StatusPending,
		}
		if s.Type == StepTypeApproval {
			approvals[s.Key] = &approvalGate{ch: make(chan approvalDecision, 1)}
		}
	}
	return &Engine{
		steps:          steps,
		layers:         layers,
		maxConcurrency: maxConcurrency,
		execFn:         execFn,
		onChange:       onChange,
		states:         states,
		approvals:      approvals,
	}, nil
}

// Snapshot returns an ordered copy of all step states.
func (e *Engine) Snapshot() []StepState {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]StepState, 0, len(e.steps))
	for _, s := range e.steps {
		st := *e.states[s.Key]
		out = append(out, st)
	}
	return out
}

// Approve unblocks an approval step with approve or reject.
func (e *Engine) Approve(stepKey string, approved bool, comment string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	gate, ok := e.approvals[stepKey]
	if !ok {
		return fmt.Errorf("step %q is not an approval step", stepKey)
	}
	if st := e.states[stepKey]; st.Status != StatusWaitingApproval {
		return fmt.Errorf("step %q is in status %q, not waiting_approval", stepKey, st.Status)
	}
	if gate.submitted || e.canceled || e.failed || e.rejected {
		return fmt.Errorf("step %q no longer accepts decisions", stepKey)
	}
	gate.submitted = true
	gate.ch <- approvalDecision{approved: approved, comment: comment}
	return nil
}

// Cancel aborts the running DAG.
func (e *Engine) Cancel() {
	e.mu.Lock()
	e.canceled = true
	cancel := e.cancelRun
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (e *Engine) emit(st StepState) {
	if e.onChange != nil {
		e.onChange(st)
	}
}

// Run executes the full DAG until all steps reach a terminal state.
func (e *Engine) Run(parentCtx context.Context) error {
	ctx, cancel := context.WithCancel(parentCtx)
	e.mu.Lock()
	e.cancelRun = cancel
	e.mu.Unlock()
	defer cancel()

	sem := make(chan struct{}, e.maxConcurrency)
	doneCh := make(chan string, len(e.steps))
	var wg sync.WaitGroup
	runningCount := 0

	scheduleReady := func() {
		var toEmit []StepState

		e.mu.Lock()
		if e.failed || e.canceled || e.rejected || ctx.Err() != nil {
			for _, s := range e.steps {
				st := e.states[s.Key]
				if st.Status == StatusPending {
					if e.failed || e.rejected {
						st.Status = StatusSkipped
					} else {
						st.Status = StatusCanceled
					}
					toEmit = append(toEmit, *st)
				}
			}
			e.mu.Unlock()
			for _, st := range toEmit {
				e.emit(st)
			}
			return
		}

		var toLaunch []StepDef
		for _, s := range e.steps {
			st := e.states[s.Key]
			if st.Status != StatusPending {
				continue
			}
			ready := true
			for _, dep := range s.DependsOn {
				if e.states[dep].Status != StatusSucceeded {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}

			now := time.Now()
			st.StartedAt = &now
			if s.Type == StepTypeApproval {
				st.Status = StatusWaitingApproval
			} else {
				st.Status = StatusRunning
			}
			toEmit = append(toEmit, *st)
			toLaunch = append(toLaunch, s)
			runningCount++
		}
		e.mu.Unlock()

		for _, st := range toEmit {
			e.emit(st)
		}

		for _, stepCopy := range toLaunch {
			stepCopy := stepCopy
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { doneCh <- stepCopy.Key }()

				if stepCopy.Type == StepTypeApproval {
					e.runApprovalStep(ctx, stepCopy)
					return
				}

				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					e.finishStep(stepCopy.Key, StatusCanceled, "pipeline canceled")
					return
				}

				err := e.execFn(ctx, stepCopy)
				if err != nil {
					if ctx.Err() != nil {
						e.finishStep(stepCopy.Key, StatusCanceled, "canceled")
					} else {
						e.finishStep(stepCopy.Key, StatusFailed, err.Error())
						e.mu.Lock()
						if !e.failed {
							e.failed = true
							e.firstErr = fmt.Errorf("step %q failed: %w", stepCopy.Key, err)
						}
						e.mu.Unlock()
						cancel()
					}
					return
				}
				e.finishStep(stepCopy.Key, StatusSucceeded, "")
			}()
		}
	}

	scheduleReady()
	for runningCount > 0 {
		<-doneCh
		runningCount--
		scheduleReady()
	}
	wg.Wait()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rejected {
		return e.firstErr
	}
	if e.canceled || parentCtx.Err() != nil {
		return context.Canceled
	}
	return e.firstErr
}

func (e *Engine) runApprovalStep(ctx context.Context, step StepDef) {
	ch := e.approvals[step.Key].ch
	select {
	case dec := <-ch:
		if dec.approved {
			e.finishStep(step.Key, StatusSucceeded, "")
		} else {
			msg := dec.comment
			if msg == "" {
				msg = "rejected by reviewer"
			}
			e.finishStep(step.Key, StatusRejected, msg)
			e.mu.Lock()
			e.rejected = true
			if e.firstErr == nil {
				e.firstErr = fmt.Errorf("step %q rejected: %s", step.Key, msg)
			}
			cancel := e.cancelRun
			e.mu.Unlock()
			cancel()
		}
	case <-ctx.Done():
		e.finishStep(step.Key, StatusCanceled, "canceled while waiting for approval")
	}
}

func (e *Engine) finishStep(key string, status StepStatus, errMsg string) {
	e.mu.Lock()
	st := e.states[key]
	now := time.Now()
	st.Status = status
	st.Error = errMsg
	st.FinishedAt = &now
	snapshot := *st
	e.mu.Unlock()
	e.emit(snapshot)
}
