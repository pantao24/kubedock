package dag

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidate_CycleAndErrors(t *testing.T) {
	if err := Validate(nil); err == nil {
		t.Fatal("expected error for empty steps")
	}

	err := Validate([]StepDef{
		{Key: "a", DependsOn: []string{"b"}},
		{Key: "b", DependsOn: []string{"a"}},
	})
	if err == nil {
		t.Fatal("expected cycle detection error")
	}

	err = Validate([]StepDef{
		{Key: "a", DependsOn: []string{"missing"}},
	})
	if err == nil {
		t.Fatal("expected unknown dependency error")
	}
}

func TestComputeLayers_Diamond(t *testing.T) {
	steps := []StepDef{
		{Key: "clone", Type: StepTypeContainer},
		{Key: "test", Type: StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "lint", Type: StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "build", Type: StepTypeKanikoBuild, DependsOn: []string{"test", "lint"}},
	}
	layers, err := ComputeLayers(steps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if layers["clone"] != 0 || layers["test"] != 1 || layers["lint"] != 1 || layers["build"] != 2 {
		t.Fatalf("unexpected layers: %+v", layers)
	}
}

func TestEngine_ParallelExecutionAndApproval(t *testing.T) {
	steps := []StepDef{
		{Key: "clone", Name: "Clone", Type: StepTypeContainer},
		{Key: "test", Name: "Unit Test", Type: StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "lint", Name: "Lint", Type: StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "approve", Name: "Prod Approval", Type: StepTypeApproval, DependsOn: []string{"test", "lint"}},
		{Key: "deploy", Name: "Deploy Prod", Type: StepTypeK8sDeploy, DependsOn: []string{"approve"}},
	}

	var active int32
	var maxActive int32
	waitApproval := make(chan struct{})

	var eng *Engine
	var err error
	eng, err = NewEngine(steps, 4, func(ctx context.Context, s StepDef) error {
		cur := atomic.AddInt32(&active, 1)
		for {
			prev := atomic.LoadInt32(&maxActive)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxActive, prev, cur) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		return nil
	}, func(st StepState) {
		// Ensure calling Snapshot() inside onChange never deadlocks.
		_ = eng.Snapshot()
		if st.Key == "approve" && st.Status == StatusWaitingApproval {
			close(waitApproval)
		}
	})
	if err != nil {
		t.Fatalf("NewEngine error: %v", err)
	}

	go func() {
		<-waitApproval
		if err := eng.Approve("approve", true, "LGTM"); err != nil {
			t.Errorf("Approve failed: %v", err)
		}
	}()

	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if atomic.LoadInt32(&maxActive) < 2 {
		t.Fatalf("expected parallel execution of test & lint, maxActive=%d", maxActive)
	}
	for _, st := range eng.Snapshot() {
		if st.Status != StatusSucceeded {
			t.Fatalf("expected step %q succeeded, got %q", st.Key, st.Status)
		}
	}
}

func TestEngine_FailureSkipsDownstream(t *testing.T) {
	steps := []StepDef{
		{Key: "clone", Type: StepTypeContainer},
		{Key: "test", Type: StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "build", Type: StepTypeKanikoBuild, DependsOn: []string{"test"}},
	}

	eng, err := NewEngine(steps, 2, func(ctx context.Context, s StepDef) error {
		if s.Key == "test" {
			return errors.New("unit test failed")
		}
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("NewEngine error: %v", err)
	}

	if err := eng.Run(context.Background()); err == nil {
		t.Fatal("expected run error when test fails")
	}

	snap := eng.Snapshot()
	if snap[0].Status != StatusSucceeded || snap[1].Status != StatusFailed || snap[2].Status != StatusSkipped {
		t.Fatalf("unexpected statuses: %+v", snap)
	}
}

func TestApprovalRejectionIsNotCancellation(t *testing.T) {
	waiting := make(chan struct{})
	engine, err := NewEngine([]StepDef{{Key: "gate", Type: StepTypeApproval}}, 1, nil, func(st StepState) {
		if st.Status == StatusWaitingApproval {
			close(waiting)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- engine.Run(t.Context()) }()
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("gate did not open")
	}
	if err := engine.Approve("gate", false, "denied"); err != nil {
		t.Fatal(err)
	}
	if err := engine.Approve("gate", true, "late"); err == nil {
		t.Fatal("accepted second decision")
	}
	select {
	case err := <-done:
		if err == nil || errors.Is(err, context.Canceled) || engine.Snapshot()[0].Status != StatusRejected {
			t.Fatalf("got %v, %+v", err, engine.Snapshot())
		}
	case <-time.After(time.Second):
		t.Fatal("rejection stalled")
	}
}
