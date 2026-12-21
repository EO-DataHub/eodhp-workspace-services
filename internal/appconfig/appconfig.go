package appconfig

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"os"
	"strings"

	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v2"
)

// Config holds all configuration details
type Config struct {
	Host         string             `yaml:"host"`
	BasePath     string             `yaml:"basePath"`
	DocsPath     string             `yaml:"docsPath"`
	Accounts     AccountsConfig     `yaml:"accounts"`
	Workspaces   WorkspacesConfig   `yaml:"workspaces"`
	Database     DatabaseConfig     `yaml:"database"`
	Pulsar       PulsarConfig       `yaml:"pulsar"`
	Keycloak     KeycloakConfig     `yaml:"keycloak"`
	AWS          AWSConfig          `yaml:"aws"`
	Files        FilesConfig        `yaml:"files"`
	Providers    ProvidersConfig    `yaml:"providers"`
	PinSets      PinSetsConfig      `yaml:"pinSets"`
	CreditStatus CreditStatusConfig `yaml:"creditStatus"`
}

// DefaultCreditStatusSubscription is the subscription the credit status
// consumer uses when none is configured.
const DefaultCreditStatusSubscription = "workspace-services-credit-status"

// CreditStatusConfig defines the credit status consumer settings.
type CreditStatusConfig struct {
	// Topic carries the workspace credit status transitions.
	Topic string `yaml:"topic"`
	// Subscription is the Pulsar subscription name.
	Subscription string `yaml:"subscription"`
	// CreditsURL is the link to the Credits page that the emails give.
	CreditsURL string `yaml:"creditsUrl"`
	// SendEmails turns sending on. When off, the consumer only logs the emails.
	SendEmails bool `yaml:"sendEmails"`
}

// ValidateCreditStatus checks the settings the credit status consumer needs.
// With sendEmails on, the emails need a sender address, or SES refuses every
// one, and the Credits page link and the helpdesk address, or they go out with
// a gap in the text.
func (c *Config) ValidateCreditStatus() error {
	var missing []string
	if c.CreditStatus.Topic == "" {
		missing = append(missing, "creditStatus.topic")
	}
	if c.CreditStatus.SendEmails {
		if c.CreditStatus.CreditsURL == "" {
			missing = append(missing, "creditStatus.creditsUrl")
		}
		if c.Accounts.ServiceAccountEmail == "" {
			missing = append(missing, "accounts.serviceAccountEmail")
		}
		if c.Accounts.HelpdeskEmail == "" {
			missing = append(missing, "accounts.helpdeskEmail")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("not configured: %s", strings.Join(missing, ", "))
	}
	return nil
}

// PinSetsConfig defines pin set settings
type PinSetsConfig struct {
	// AllowedHrefHosts are the hosts that pin set item selfHrefs can point to. Defaults to Host.
	AllowedHrefHosts []string `yaml:"allowedHrefHosts"`
}

// AccountsConfig defines the email chain for account approval requests
type AccountsConfig struct {
	ServiceAccountEmail string `yaml:"serviceAccountEmail"`
	HelpdeskEmail       string `yaml:"helpdeskEmail"`
}

// WorkspacesConfig defines workspace-level settings
type WorkspacesConfig struct {
	// Categories are the pricing categories a hub admin may assign to a workspace. They must
	// match the category_multipliers in accounting-service's pricing config.
	Categories []string `yaml:"categories"`
}

// DatabaseConfig defines the database connection details
type DatabaseConfig struct {
	Driver string `yaml:"driver"`
	Source string `yaml:"source"`
}

// PulsarConfig defines the messaging system connection details
type PulsarConfig struct {
	URL           string `yaml:"url"`
	TopicProducer string `yaml:"topicProducer"`
	TopicConsumer string `yaml:"topicConsumer"`
	Subscription  string `yaml:"subscription"`
}

// KeycloakConfig defines authentication configuration
type KeycloakConfig struct {
	ClientId string `yaml:"clientId"`
	URL      string `yaml:"url"`
	Realm    string `yaml:"realm"`
}

type S3Config struct {
	Bucket         string `yaml:"bucket"`
	Host           string `yaml:"host"`
	RoleArn        string `yaml:"roleArn"`
	Endpoint       string `yaml:"endpoint"`
	ForcePathStyle bool   `yaml:"forcePathStyle"`
	AccessKey      string `yaml:"accessKey"`
	SecretKey      string `yaml:"secretKey"`
}

type AWSConfig struct {
	Account         string   `yaml:"account"`
	Region          string   `yaml:"region"`
	WorkspaceDomain string   `yaml:"workspace_domain"`
	S3              S3Config `yaml:"s3"`
}

type FilesConfig struct {
	ResponseTimeFormat  string `yaml:"responseTimeFormat"`
	MaxUploadFormMemory int64  `yaml:"maxUploadFormMemoryMB"`
	BlockBaseURL        string `yaml:"blockBaseUrl"`
	BlockTimeoutSeconds int    `yaml:"blockTimeoutSeconds"`
}

type AirbusProviderConfig struct {
	AcessTokenURL       string `yaml:"access_token_url"`
	OpticalContractsURL string `yaml:"optical_contracts_url"`
	SARContractsURL     string `yaml:"sar_contracts_url"`
}

type PlanetProviderConfig struct {
	ValidationURL string `yaml:"validation_url"`
}

type ProvidersConfig struct {
	Airbus AirbusProviderConfig `yaml:"airbus"`
	Planet PlanetProviderConfig `yaml:"planet"`
}

// LoadConfig loads and parses the configuration from a given file path
func LoadConfig(path string) (*Config, error) {
	if path == "" {
		err := errors.New("config file path is required")
		log.Fatal().Err(err).Msg("config file not provided")
		return nil, err
	}

	// Parse the template file
	tmpl, err := template.ParseFiles(path)
	if err != nil {
		log.Fatal().Err(err).Msg("error parsing config file template")
		return nil, err
	}

	// Create a map of environment variables
	envVars := loadEnvVars()

	// Execute the template with environment variables
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, envVars)
	if err != nil {
		log.Fatal().Err(err).Msg("error executing config file template")
		return nil, err
	}

	// Load and unmarshal the YAML
	var config Config
	if err := yaml.Unmarshal(buf.Bytes(), &config); err != nil {
		log.Fatal().Err(err).Msg("failed to unmarshal config YAML")
		return nil, err
	}

	if config.CreditStatus.Subscription == "" {
		config.CreditStatus.Subscription = DefaultCreditStatusSubscription
	}

	// Not fatal: only setting a workspace category needs this, so the rest of the service can run
	if len(config.Workspaces.Categories) == 0 {
		log.Warn().Msg("no workspaces.categories configured: hub admins will not be able to set workspace categories")
	}

	return &config, nil
}

// loadEnvVars loads environment variables into a map
func loadEnvVars() map[string]string {
	envVars := make(map[string]string)
	for _, env := range os.Environ() {
		kv := strings.SplitN(env, "=", 2)
		if len(kv) == 2 {
			envVars[kv[0]] = kv[1]
		}
	}
	return envVars
}
