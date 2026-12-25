package execution

import (
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
	"testing"
)

func TestExchangeEvidence(t *testing.T) {
	d := decimal.RequireFromString
	job := Job{ExchangeOrderID: "e", ClientOrderID: "c", Quantity: d("2")}
	if validResponse(nil, job) {
		t.Fatal("nil response")
	}
	for _, tc := range []struct {
		status, qty, price string
		valid              bool
	}{
		{"FILLED", "2", "100", true}, {"FILLED", "1", "100", false}, {"FILLED", "2", "0", false},
		{"PARTIALLY_FILLED", "0.001", "100", true}, {"PARTIALLY_FILLED", "2", "100", false}, {"PARTIALLY_FILLED", "0", "0", false},
		{"CANCELLED", "1", "100", true}, {"CANCELLED", "3", "100", false}, {"CANCELLED", "-1", "100", false},
		{"ACCEPTED", "0", "0", true}, {"SUBMITTED", "0", "0", true}, {"REJECTED", "0", "0", true},
		{"REJECTED", "1", "100", false}, {"ACCEPTED", "1", "100", false}, {"UNKNOWN", "0", "0", false},
	} {
		t.Run(tc.status+"_"+tc.qty+"@"+tc.price, func(t *testing.T) {
			r := exchanges.OrderResponse{ExchangeOrderID: "e", ClientOrderID: "c", Status: tc.status, FilledQty: d(tc.qty), AvgFillPrice: d(tc.price)}
			if validResponse(&r, job) != tc.valid {
				t.Fatal("wrong evidence decision")
			}
			for _, ids := range [][2]string{{"", "c"}, {"other", "c"}, {"e", "other"}} {
				r.ExchangeOrderID, r.ClientOrderID = ids[0], ids[1]
				if validResponse(&r, job) {
					t.Fatal("identity mismatch")
				}
			}
		})
	}
}

func TestTerminalAndRecoveryStates(t *testing.T) {
	states := []Status{StatusCREATED, StatusQUEUED, StatusCLAIMED, StatusPREFLIGHT_PASSED, StatusSUBMITTING, StatusSUBMITTED, StatusACCEPTED, StatusPARTIALLY_FILLED, StatusFILLED, StatusCANCEL_PENDING, StatusCANCELLED, StatusREJECTED, StatusUNKNOWN, StatusRECONCILIATION_REQUIRED, StatusFAILED}
	for _, from := range []Status{StatusFILLED, StatusCANCELLED, StatusREJECTED} {
		for _, to := range states {
			if s, e := Transition(from, to); e == nil || s != from {
				t.Errorf("terminal %s moved to %s", from, to)
			}
		}
	}
	for _, from := range []Status{StatusUNKNOWN, StatusRECONCILIATION_REQUIRED, StatusPARTIALLY_FILLED, StatusCANCEL_PENDING, StatusACCEPTED} {
		if CanTransition(from, StatusSUBMITTING) || CanTransition(from, StatusQUEUED) {
			t.Errorf("blind resubmit from %s", from)
		}
		if !CanTransition(from, StatusFILLED) {
			t.Errorf("cannot reconcile %s", from)
		}
	}
}
