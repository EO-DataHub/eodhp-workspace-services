package emails

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testSettings = Settings{
	HelpdeskEmail: "help@example.com",
	CreditsURL:    "https://hub.example/#/accounting/credits",
}

// sampleTransition is recorded at 15:05 in UTC+1, which is 14:05 UTC.
func sampleTransition(previous, status string, allowance *string) models.CreditStatusTransition {
	return models.CreditStatusTransition{
		UUID:           "6f1c2a8e-0000-4000-8000-000000000001",
		Workspace:      "alpha-ws",
		PreviousStatus: previous,
		Status:         status,
		Balance:        "-12.500000417",
		Allowance:      allowance,
		At:             time.Date(2026, 12, 3, 15, 5, 0, 0, time.FixedZone("UTC+1", 3600)),
	}
}

func strPtr(s string) *string { return &s }

func render(t *testing.T, kind models.CreditEmail, tr models.CreditStatusTransition) (string, string) {
	t.Helper()
	tmpl, err := LoadTemplates()
	require.NoError(t, err)
	subject, body, err := tmpl.Render(kind, tr, testSettings)
	require.NoError(t, err)
	return subject, body
}

func TestRenderCreditEmails(t *testing.T) {
	cases := map[string]struct {
		kind             models.CreditEmail
		previous, status string
		allowance        *string
		subject          string
		contains         []string
		matches          []string
	}{
		"below zero with limited allowance": {
			kind: models.CreditEmailBelowZero, previous: "in_credit", status: "in_allowance", allowance: strPtr("50.126"),
			subject:  "EO DataHub: alpha-ws has run out of credits",
			contains: []string{"50.13", "37.63"},
		},
		"below zero with unlimited allowance": {
			kind: models.CreditEmailBelowZero, previous: "in_credit", status: "in_allowance",
			subject: "EO DataHub: alpha-ws has run out of credits",
			matches: []string{`(?i)unlimited`},
		},
		"past the allowance with limited allowance": {
			kind: models.CreditEmailPastAllowance, previous: "in_allowance", status: "overdrawn", allowance: strPtr("10"),
			subject:  "EO DataHub: alpha-ws is past its credit allowance",
			contains: []string{"10.00"},
			matches:  []string{`(?i)past`},
		},
		"past the allowance with unlimited allowance": {
			kind: models.CreditEmailPastAllowance, previous: "in_allowance", status: "overdrawn",
			subject: "EO DataHub: alpha-ws is past its credit allowance",
			matches: []string{`(?i)past`},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			subject, body := render(t, c.kind, sampleTransition(c.previous, c.status, c.allowance))

			assert.Equal(t, c.subject, subject)
			assert.NotContains(t, body, "<no value>")
			assert.Regexp(t, `[Yy]our EO DataHub workspace alpha-ws`, body)
			assert.Contains(t, body, "-12.50", "balance rounded to 2 places, sign kept")
			assert.NotContains(t, body, "12.500000417")
			assert.Contains(t, body, "14:05")
			assert.Contains(t, body, "UTC")
			assert.Regexp(t, `(?i)top.?up`, body)
			assert.Contains(t, body, "help@example.com")
			assert.Contains(t, body, "https://hub.example/#/accounting/credits")
			assert.Regexp(t, `(?i)select`, body)
			assert.NotRegexp(t, `(?i)suspen`, body)
			assert.True(t, strings.HasSuffix(strings.TrimSpace(body), "The EO DataHub team"), "ends with the sign-off:\n%s", body)
			assert.NotContains(t, body, "EO DataHub Team")
			for _, want := range c.contains {
				assert.Contains(t, body, want)
			}
			for _, pattern := range c.matches {
				assert.Regexp(t, pattern, body)
			}
		})
	}
}

func TestParseTemplatesRejectsBrokenTemplates(t *testing.T) {
	t.Run("a template that does not parse stops loading", func(t *testing.T) {
		_, err := ParseTemplates(os.DirFS("testdata/bad-syntax"))
		assert.Error(t, err)
	})

	t.Run("an unknown placeholder is an error", func(t *testing.T) {
		tmpl, err := ParseTemplates(os.DirFS("testdata/unknown-placeholder"))
		if err != nil {
			return // rejected at load time, which is also fine
		}
		_, _, err = tmpl.Render(models.CreditEmailBelowZero, sampleTransition("in_credit", "in_allowance", strPtr("50")), testSettings)
		assert.Error(t, err)
	})
}
