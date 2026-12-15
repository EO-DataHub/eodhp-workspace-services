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
