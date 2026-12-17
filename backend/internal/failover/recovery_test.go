package failover

import (
	"context"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"strings"
	"testing"
)

func TestManualAndAutomaticHandoffRequireReconciliation(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "automatic", true: "manual"}[manual], func(t *testing.T) {
			runtime := &fakeRuntime{}
			service := NewService(&memSettings{}, nil, nil, runtime)
			ops := TranscriptOperations([]storage.Message{{Seq: 1, Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: "push", Name: "exec_command", InputJSON: `{"cmd":"git push origin main"}`}}}})
			request := HandoffRequest{SessionID: "thread", TargetProvider: "claude", ManualOverride: manual, Checkpoint: TaskCheckpoint{SessionID: "thread"}, ActiveToolOps: ops}
			result, err := service.ExecuteHandoff(context.Background(), request)
			if err != nil || !result.PausedForReconcile || len(runtime.switched) != 0 {
				t.Fatalf("unsafe switch: %+v %v", result, err)
			}
			request.ActiveToolOps = nil
			result, err = service.ExecuteHandoff(context.Background(), request)
			if err != nil || !result.PausedForReconcile {
				t.Fatalf("lost pending guard: %+v %v", result, err)
			}
			if _, err = service.Reconcile("thread", "push", "done"); err != nil {
				t.Fatal(err)
			}
			request.ActiveToolOps = ops
			result, err = service.ExecuteHandoff(context.Background(), request)
			if err != nil || !result.OK || len(runtime.switched) != 1 || !strings.Contains(result.BoundedContextPrompt, "user confirmed done") {
				t.Fatalf("reconciliation not retained: %+v %v", result, err)
			}
		})
	}
}
func TestPendingConsequentialOperationBlocksRecovery(t *testing.T) {
	cp := TaskCheckpoint{PendingToolOps: []ToolOperation{{ID: "send", Tool: "send_email", Status: "pending", Consequential: true}}}
	if ReconcileReason(cp) == "" {
		t.Fatal("pending action should block")
	}
	cp.PendingToolOps[0].Status = "completed"
	if ReconcileReason(cp) != "" {
		t.Fatal("completed action should not block")
	}
}
