// Package emails holds the plain text emails the service sends and the code
// that fills them in.
package emails

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"math/big"
	"strings"
	"text/template"
	"time"

	"github.com/EO-DataHub/eodhp-workspace-services/models"
)

//go:embed below-zero.txt past-allowance.txt
var embedTemplates embed.FS

// templateFiles maps each kind of credit email to its template file.
var templateFiles = map[models.CreditEmail]string{
	models.CreditEmailBelowZero:     "below-zero.txt",
	models.CreditEmailPastAllowance: "past-allowance.txt",
}

// Settings are the deployment values the credit emails show.
type Settings struct {
	HelpdeskEmail string
	CreditsURL    string
}

// Templates holds the parsed credit email templates.
type Templates struct {
	byKind map[models.CreditEmail]*template.Template
}

// LoadTemplates parses the templates built into the binary.
func LoadTemplates() (*Templates, error) {
	return ParseTemplates(embedTemplates)
}

// ParseTemplates parses one template per kind of credit email from fsys, and
// fills each in once with sample values so a broken template fails here.
func ParseTemplates(fsys fs.FS) (*Templates, error) {
	t := &Templates{byKind: map[models.CreditEmail]*template.Template{}}
	for kind, file := range templateFiles {
		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, fmt.Errorf("reading email template %s: %w", file, err)
		}
		tmpl, err := template.New(file).Option("missingkey=error").Parse(string(src))
		if err != nil {
			return nil, fmt.Errorf("parsing email template %s: %w", file, err)
		}
		t.byKind[kind] = tmpl
	}

	sampleAllowance := "50"
	sample := models.CreditStatusTransition{
		UUID: "sample", Workspace: "sample-ws", Balance: "-1", Allowance: &sampleAllowance, At: time.Now(),
	}
	for kind := range t.byKind {
		for _, allowance := range []*string{&sampleAllowance, nil} {
			sample.Allowance = allowance
			if _, _, err := t.Render(kind, sample, Settings{HelpdeskEmail: "help@example.com", CreditsURL: "https://example.com"}); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

// Render fills in the template for kind and returns the subject (the first
// line of the output) and the body (the rest).
func (t *Templates) Render(kind models.CreditEmail, tr models.CreditStatusTransition, settings Settings) (string, string, error) {
	tmpl, ok := t.byKind[kind]
	if !ok {
		return "", "", fmt.Errorf("no email template for kind %q", kind)
	}

	data, err := templateData(tr, settings)
	if err != nil {
		return "", "", err
	}

	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		return "", "", fmt.Errorf("filling in email template %s: %w", tmpl.Name(), err)
	}

	subject, body, _ := strings.Cut(out.String(), "\n")
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", "", fmt.Errorf("email template %s has an empty subject line", tmpl.Name())
	}
	return subject, strings.TrimLeft(body, "\n"), nil
}

// templateData builds the placeholders. A map is used so that missingkey=error
// rejects any placeholder not listed here.
func templateData(tr models.CreditStatusTransition, settings Settings) (map[string]any, error) {
	balance, err := models.ParseDecimal(tr.Balance)
	if err != nil {
		return nil, fmt.Errorf("balance: %w", err)
	}

	allowanceText, creditsLeftText := "unlimited", ""
	unlimited := tr.Allowance == nil
	if !unlimited {
		allowance, err := models.ParseDecimal(*tr.Allowance)
		if err != nil {
			return nil, fmt.Errorf("allowance: %w", err)
		}
		allowanceText = roundDecimal(allowance)
		creditsLeftText = roundDecimal(new(big.Rat).Add(balance, allowance))
	}

	return map[string]any{
		"Workspace":     tr.Workspace,
		"Balance":       roundDecimal(balance),
		"Allowance":     allowanceText,
		"Unlimited":     unlimited,
		"CreditsLeft":   creditsLeftText,
		"At":            tr.At.UTC().Format("2 January 2006 at 15:04 UTC"),
		"HelpdeskEmail": settings.HelpdeskEmail,
		"CreditsURL":    settings.CreditsURL,
	}, nil
}

// roundDecimal rounds to 2 decimal places, halves away from zero.
func roundDecimal(r *big.Rat) string {
	s := r.FloatString(2)
	if s == "-0.00" {
		return "0.00"
	}
	return s
}
