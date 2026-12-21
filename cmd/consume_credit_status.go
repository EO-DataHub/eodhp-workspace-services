package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/EO-DataHub/eodhp-workspace-services/api/services"
	"github.com/EO-DataHub/eodhp-workspace-services/emails"
	awsclient "github.com/EO-DataHub/eodhp-workspace-services/internal/aws"
	"github.com/EO-DataHub/eodhp-workspace-services/internal/creditstatus"
	"github.com/EO-DataHub/eodhp-workspace-services/internal/events"
	"github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

var consumeCreditStatusCmd = &cobra.Command{
	Use:   "consume-credit-status",
	Short: "Run the Pulsar consumer that emails workspace owners when a workspace's credit status changes",
	Run: func(cmd *cobra.Command, args []string) {

		// Load the config, initialize the database and set up logging
		commonSetUp()

		cfg := appCfg.CreditStatus
		if err := appCfg.ValidateCreditStatus(); err != nil {
			log.Fatal().Err(err).Msg("Invalid credit status config")
		}

		// Refuse to start with a broken email template
		templates, err := emails.LoadTemplates()
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to load credit status email templates")
		}

		handler := &creditstatus.Handler{
			Store:      workspaceDB,
			Workspaces: workspaceDB,
			Users:      &tokenRefreshingUsers{kc: keycloakClient},
			Sender:     &emails.SESSender{Client: awsclient.NewSESClient(awsCfg)},
			Templates:  templates,
			From:       appCfg.Accounts.ServiceAccountEmail,
			Settings: emails.Settings{
				HelpdeskEmail: appCfg.Accounts.HelpdeskEmail,
				CreditsURL:    cfg.CreditsURL,
			},
			SendEmails:    cfg.SendEmails,
			MaxDeliveries: events.CreditStatusMaxDeliveries,
		}

		consumer, err := events.NewCreditStatusConsumer(appCfg.Pulsar.URL, cfg.Topic, cfg.Subscription)
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to initialize credit status consumer")
		}
		defer consumer.Close()

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx = log.Logger.WithContext(ctx)

		log.Info().
			Str("topic", cfg.Topic).
			Str("subscription", cfg.Subscription).
			Bool("send_emails", cfg.SendEmails).
			Msg("Consuming credit status transitions")

		for {
			msg, err := consumer.ReceiveMessage(ctx)
			if err != nil {
				if ctx.Err() != nil {
					log.Info().Msg("Shutting down credit status consumer")
					return
				}
				log.Error().Err(err).Msg("Error receiving message")
				continue
			}

			handler.Process(ctx, consumer, msg)
		}
	},
}

// tokenRefreshingUsers gets a fresh Keycloak token before each user lookup,
// so a long-running consumer never uses an expired one.
type tokenRefreshingUsers struct {
	kc *services.KeycloakClient
}

func (u *tokenRefreshingUsers) GetUser(username string) (*models.User, error) {
	if err := u.kc.GetToken(); err != nil {
		return nil, fmt.Errorf("authenticating with Keycloak: %w", err)
	}
	return u.kc.GetUser(username)
}

func init() {
	rootCmd.AddCommand(consumeCreditStatusCmd)
}
