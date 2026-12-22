package execution_test

import (
	"testing"

	"github.com/trading-platform/backend/internal/execution"
)

func TestStateTransitions(t *testing.T) {
	if _, err := execution.Transition(execution.StatusCREATED, execution.StatusQUEUED); err != nil {
		t.Fatalf("expected CREATED -> QUEUED to succeed: %v", err)
	}
	if _, err := execution.Transition(execution.StatusFILLED, execution.StatusSUBMITTING); err == nil {
		t.Fatal("expected FILLED -> SUBMITTING to fail")
	}
	if _, err := execution.Transition(execution.StatusSUBMITTING, execution.StatusRECONCILIATION_REQUIRED); err != nil {
		t.Fatalf("expected SUBMITTING -> RECONCILIATION_REQUIRED to succeed: %v", err)
	}
}
