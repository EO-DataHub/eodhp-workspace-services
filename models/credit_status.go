package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Credit statuses a workspace can be in, as published by accounting-service.
const (
	CreditStatusInCredit    = "in_credit"
	CreditStatusInAllowance = "in_allowance"
	CreditStatusOverdrawn   = "overdrawn"
)

var knownCreditStatuses = map[string]bool{
	CreditStatusInCredit:    true,
	CreditStatusInAllowance: true,
	CreditStatusOverdrawn:   true,
}

var (
	// ErrMalformedCreditStatusTransition is returned for a message that is not
	// valid JSON or lacks a required field.
	ErrMalformedCreditStatusTransition = errors.New("malformed credit status transition")

	// ErrUnknownCreditStatus is returned for a well-formed message whose status
	// or previous_status this service does not know. Such a message may become
	// valid after an upgrade, so it must not be recorded as handled.
	ErrUnknownCreditStatus = errors.New("unknown credit status")
)

// CreditEmail is the kind of email a credit status transition sends.
type CreditEmail string

const (
	CreditEmailNone          CreditEmail = ""
	CreditEmailBelowZero     CreditEmail = "below_zero"
	CreditEmailPastAllowance CreditEmail = "past_allowance"
)

// CreditStatusTransition is one change of a workspace's credit status.
// Balance and Allowance are decimal strings kept exactly as received;
// a nil Allowance means the allowance is unlimited.
type CreditStatusTransition struct {
	UUID           string    `json:"uuid"`
	Workspace      string    `json:"workspace"`
	Status         string    `json:"status"`
	PreviousStatus string    `json:"previous_status"`
	Balance        string    `json:"balance"`
	Allowance      *string   `json:"allowance"`
	At             time.Time `json:"at"`
}

// CreditStatusOutcome is what was done for a handled transition.
type CreditStatusOutcome struct {
	Email CreditEmail
	// Username is the owner the email was for. The email address is not
	// kept: Keycloak has it.
	Username string
	Sent     bool
}

// ParseCreditStatusTransition decodes and validates a transition message.
// Errors wrap ErrMalformedCreditStatusTransition or ErrUnknownCreditStatus.
func ParseCreditStatusTransition(payload []byte) (CreditStatusTransition, error) {
	var raw struct {
		UUID           *string    `json:"uuid"`
		Workspace      *string    `json:"workspace"`
		Status         *string    `json:"status"`
		PreviousStatus *string    `json:"previous_status"`
		Balance        *string    `json:"balance"`
		Allowance      *string    `json:"allowance"`
		At             *time.Time `json:"at"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return CreditStatusTransition{}, fmt.Errorf("%w: %v", ErrMalformedCreditStatusTransition, err)
	}

	required := []struct {
		name  string
		value *string
	}{
		{"uuid", raw.UUID},
		{"workspace", raw.Workspace},
		{"status", raw.Status},
		{"previous_status", raw.PreviousStatus},
		{"balance", raw.Balance},
	}
	for _, f := range required {
		if f.value == nil || *f.value == "" {
			return CreditStatusTransition{}, fmt.Errorf("%w: missing %s", ErrMalformedCreditStatusTransition, f.name)
		}
	}
	if raw.At == nil {
		return CreditStatusTransition{}, fmt.Errorf("%w: missing at", ErrMalformedCreditStatusTransition)
	}
	if _, err := ParseDecimal(*raw.Balance); err != nil {
		return CreditStatusTransition{}, fmt.Errorf("%w: balance: %v", ErrMalformedCreditStatusTransition, err)
	}
	if raw.Allowance != nil {
		if _, err := ParseDecimal(*raw.Allowance); err != nil {
			return CreditStatusTransition{}, fmt.Errorf("%w: allowance: %v", ErrMalformedCreditStatusTransition, err)
		}
	}

	if !knownCreditStatuses[*raw.Status] {
		return CreditStatusTransition{}, fmt.Errorf("%w: status %q", ErrUnknownCreditStatus, *raw.Status)
	}
	if !knownCreditStatuses[*raw.PreviousStatus] {
		return CreditStatusTransition{}, fmt.Errorf("%w: previous_status %q", ErrUnknownCreditStatus, *raw.PreviousStatus)
	}

	return CreditStatusTransition{
		UUID:           *raw.UUID,
		Workspace:      *raw.Workspace,
		Status:         *raw.Status,
		PreviousStatus: *raw.PreviousStatus,
		Balance:        *raw.Balance,
		Allowance:      raw.Allowance,
		At:             *raw.At,
	}, nil
}

// EmailKind returns the email this transition sends, if any.
func (tr CreditStatusTransition) EmailKind() CreditEmail {
	switch {
	case tr.Status == CreditStatusOverdrawn && tr.PreviousStatus != CreditStatusOverdrawn:
		return CreditEmailPastAllowance
	case tr.PreviousStatus == CreditStatusInCredit && tr.Status == CreditStatusInAllowance:
		return CreditEmailBelowZero
	default:
		return CreditEmailNone
	}
}

// ParseDecimal parses a decimal string, such as "-12.500000417" or "1E+2",
// exactly.
func ParseDecimal(s string) (*big.Rat, error) {
	if strings.Contains(s, "/") {
		return nil, fmt.Errorf("not a decimal: %q", s)
	}
	r, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok {
		return nil, fmt.Errorf("not a decimal: %q", s)
	}
	return r, nil
}
