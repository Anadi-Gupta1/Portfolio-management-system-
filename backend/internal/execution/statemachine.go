package execution

import "fmt"

type Status string

const (
	StatusCREATED                 Status = "CREATED"
	StatusQUEUED                  Status = "QUEUED"
	StatusCLAIMED                 Status = "CLAIMED"
	StatusPREFLIGHT_PASSED        Status = "PREFLIGHT_PASSED"
	StatusSUBMITTING              Status = "SUBMITTING"
	StatusSUBMITTED               Status = "SUBMITTED"
	StatusACCEPTED                Status = "ACCEPTED"
	StatusPARTIALLY_FILLED        Status = "PARTIALLY_FILLED"
	StatusFILLED                  Status = "FILLED"
	StatusCANCEL_PENDING          Status = "CANCEL_PENDING"
	StatusCANCELLED               Status = "CANCELLED"
	StatusREJECTED                Status = "REJECTED"
	StatusUNKNOWN                 Status = "UNKNOWN"
	StatusRECONCILIATION_REQUIRED Status = "RECONCILIATION_REQUIRED"
	StatusFAILED                  Status = "FAILED"
)

var validTransitions = map[Status]map[Status]bool{
	StatusCREATED: {
		StatusQUEUED: true,
		StatusFAILED: true,
	},
	StatusQUEUED: {
		StatusCLAIMED:                 true,
		StatusPREFLIGHT_PASSED:        true,
		StatusCANCEL_PENDING:          true,
		StatusREJECTED:                true,
		StatusFAILED:                  true,
		StatusCANCELLED:               true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusCLAIMED: {
		StatusPREFLIGHT_PASSED:        true,
		StatusSUBMITTING:              true,
		StatusCANCEL_PENDING:          true,
		StatusCANCELLED:               true,
		StatusRECONCILIATION_REQUIRED: true,
		StatusFAILED:                  true,
	},
	StatusPREFLIGHT_PASSED: {
		StatusSUBMITTING:              true,
		StatusREJECTED:                true,
		StatusFAILED:                  true,
		StatusCANCELLED:               true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusSUBMITTING: {
		StatusSUBMITTED:               true,
		StatusACCEPTED:                true,
		StatusPARTIALLY_FILLED:        true,
		StatusFILLED:                  true,
		StatusREJECTED:                true,
		StatusUNKNOWN:                 true,
		StatusRECONCILIATION_REQUIRED: true,
		StatusFAILED:                  true,
	},
	StatusSUBMITTED: {
		StatusACCEPTED:                true,
		StatusPARTIALLY_FILLED:        true,
		StatusFILLED:                  true,
		StatusCANCEL_PENDING:          true,
		StatusCANCELLED:               true,
		StatusREJECTED:                true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusACCEPTED: {
		StatusPARTIALLY_FILLED:        true,
		StatusFILLED:                  true,
		StatusCANCEL_PENDING:          true,
		StatusCANCELLED:               true,
		StatusREJECTED:                true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusPARTIALLY_FILLED: {
		StatusPARTIALLY_FILLED:        true,
		StatusFILLED:                  true,
		StatusCANCEL_PENDING:          true,
		StatusCANCELLED:               true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusCANCEL_PENDING: {
		StatusCANCELLED:               true,
		StatusFILLED:                  true,
		StatusPARTIALLY_FILLED:        true,
		StatusRECONCILIATION_REQUIRED: true,
	},
	StatusUNKNOWN: {
		StatusRECONCILIATION_REQUIRED: true,
		StatusACCEPTED:                true,
		StatusPARTIALLY_FILLED:        true,
		StatusFILLED:                  true,
		StatusREJECTED:                true,
		StatusFAILED:                  true,
	},
	StatusRECONCILIATION_REQUIRED: {
		StatusACCEPTED:         true,
		StatusPARTIALLY_FILLED: true,
		StatusFILLED:           true,
		StatusCANCELLED:        true,
		StatusREJECTED:         true,
		StatusFAILED:           true,
	},
}

func CanTransition(from, to Status) bool {
	targets, ok := validTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

func Transition(from, to Status) (Status, error) {
	if !CanTransition(from, to) {
		return from, fmt.Errorf("invalid execution state transition: %s -> %s", from, to)
	}
	return to, nil
}
