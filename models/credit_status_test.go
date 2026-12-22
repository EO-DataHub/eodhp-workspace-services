package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fullTransitionJSON = `{
	"uuid": "6f1c2a8e-0000-4000-8000-000000000001",
	"workspace": "alpha-ws",
	"status": "in_allowance",
	"previous_status": "in_credit",
	"balance": "-12.500000417",
	"allowance": "50.1234567891",
	"at": "2026-12-03T14:05:00Z"
}`

func TestParseCreditStatusTransition(t *testing.T) {
	t.Run("full message keeps every digit", func(t *testing.T) {
		tr, err := ParseCreditStatusTransition([]byte(fullTransitionJSON))
		require.NoError(t, err)

		assert.Equal(t, "6f1c2a8e-0000-4000-8000-000000000001", tr.UUID)
		assert.Equal(t, "alpha-ws", tr.Workspace)
		assert.EqualValues(t, "in_allowance", tr.Status)
		assert.EqualValues(t, "in_credit", tr.PreviousStatus)
		assert.Equal(t, "-12.500000417", tr.Balance)
		require.NotNil(t, tr.Allowance)
		assert.Equal(t, "50.1234567891", *tr.Allowance)
		assert.True(t, tr.At.Equal(time.Date(2026, 12, 3, 14, 5, 0, 0, time.UTC)))
	})

	t.Run("null allowance means unlimited", func(t *testing.T) {
		tr, err := ParseCreditStatusTransition([]byte(`{"uuid":"u1","workspace":"alpha-ws","status":"overdrawn","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`))
		require.NoError(t, err)
		assert.Nil(t, tr.Allowance)
	})

	rejected := map[string]string{
		"bad JSON":                `{"uuid": "u1",`,
		"missing uuid":            `{"workspace":"alpha-ws","status":"overdrawn","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		"missing workspace":       `{"uuid":"u1","status":"overdrawn","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		"missing status":          `{"uuid":"u1","workspace":"alpha-ws","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		"missing previous_status": `{"uuid":"u1","workspace":"alpha-ws","status":"overdrawn","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		"unknown status":          `{"uuid":"u1","workspace":"alpha-ws","status":"suspended","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		"unknown previous_status": `{"uuid":"u1","workspace":"alpha-ws","status":"overdrawn","previous_status":"suspended","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
	}
	for name, payload := range rejected {
		t.Run("rejects "+name, func(t *testing.T) {
			_, err := ParseCreditStatusTransition([]byte(payload))
			assert.Error(t, err)
		})
	}
}

func TestCreditStatusTransitionEmailKind(t *testing.T) {
	cases := []struct {
		previous, status string
		want             CreditEmail
	}{
		{"in_credit", "in_allowance", CreditEmailBelowZero},
		{"in_credit", "overdrawn", CreditEmailPastAllowance},
		{"in_allowance", "overdrawn", CreditEmailPastAllowance},
		{"overdrawn", "in_allowance", CreditEmailNone},
		{"in_allowance", "in_credit", CreditEmailNone},
		{"overdrawn", "in_credit", CreditEmailNone},
	}
	for _, c := range cases {
		t.Run(c.previous+" to "+c.status, func(t *testing.T) {
			tr := CreditStatusTransition{UUID: "u1", Workspace: "alpha-ws", PreviousStatus: c.previous, Status: c.status, Balance: "0"}
			assert.Equal(t, c.want, tr.EmailKind())
		})
	}
}
