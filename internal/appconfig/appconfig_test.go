package appconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadConfigFrom(t *testing.T, yaml string) *Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yaml), 0o600))
	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	return cfg
}

func TestLoadConfigCreditStatus(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		cfg := loadConfigFrom(t, "workspaces:\n  categories: [standard]\n")

		assert.Equal(t, "workspace-services-credit-status", cfg.CreditStatus.Subscription)
		assert.False(t, cfg.CreditStatus.SendEmails)
	})

	t.Run("loads each field", func(t *testing.T) {
		cfg := loadConfigFrom(t, `workspaces:
  categories: [standard]
creditStatus:
  topic: persistent://public/default/workspace-credit-status-transitions
  subscription: my-sub
  creditsUrl: https://hub.example/#/accounting/credits
  sendEmails: true
`)

		assert.Equal(t, "persistent://public/default/workspace-credit-status-transitions", cfg.CreditStatus.Topic)
		assert.Equal(t, "my-sub", cfg.CreditStatus.Subscription)
		assert.Equal(t, "https://hub.example/#/accounting/credits", cfg.CreditStatus.CreditsURL)
		assert.True(t, cfg.CreditStatus.SendEmails)
	})
}

func TestValidateCreditStatus(t *testing.T) {
	valid := func() *Config {
		return &Config{
			Accounts: AccountsConfig{ServiceAccountEmail: "platform@example.com", HelpdeskEmail: "help@example.com"},
			CreditStatus: CreditStatusConfig{
				Topic:      "persistent://public/default/workspace-credit-status-transitions",
				CreditsURL: "https://hub.example/#/accounting/credits",
				SendEmails: true,
			},
		}
	}

	t.Run("a full config is valid", func(t *testing.T) {
		assert.NoError(t, valid().ValidateCreditStatus())
	})

	for name, c := range map[string]struct {
		change  func(*Config)
		missing string
	}{
		"no topic":          {change: func(c *Config) { c.CreditStatus.Topic = "" }, missing: "creditStatus.topic"},
		"no credits url":    {change: func(c *Config) { c.CreditStatus.CreditsURL = "" }, missing: "creditStatus.creditsUrl"},
		"no sender address": {change: func(c *Config) { c.Accounts.ServiceAccountEmail = "" }, missing: "accounts.serviceAccountEmail"},
		"no helpdesk email": {change: func(c *Config) { c.Accounts.HelpdeskEmail = "" }, missing: "accounts.helpdeskEmail"},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			cfg := valid()
			c.change(cfg)
			err := cfg.ValidateCreditStatus()
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.missing)
		})
	}

	t.Run("with sendEmails off only the topic is needed", func(t *testing.T) {
		cfg := &Config{CreditStatus: CreditStatusConfig{Topic: "persistent://public/default/workspace-credit-status-transitions"}}
		assert.NoError(t, cfg.ValidateCreditStatus())
	})
}
