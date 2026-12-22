package creditstatus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/EO-DataHub/eodhp-workspace-services/emails"
	"github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/apache/pulsar-client-go/pulsar"
	"github.com/rs/zerolog"
)

// Store records which transitions have been handled.
type Store interface {
	IsCreditStatusTransitionHandled(id string) (bool, error)
	LatestCreditStatusTransitionAt(workspace string) (time.Time, bool, error)
	RecordCreditStatusTransition(tr models.CreditStatusTransition, outcome models.CreditStatusOutcome) error
}

// Handler handles credit status transitions. With SendEmails off it logs the
// email it would send and records the transition as handled but not sent.
type Handler struct {
	Store      Store
	Workspaces WorkspaceGetter
	Users      UserGetter
	Sender     emails.Sender
	Templates  *emails.Templates
	From       string
	Settings   emails.Settings
	SendEmails bool
	// MaxDeliveries is the subscription's DLQ MaxDeliveries. When a message
	// fails on its last delivery, Process logs that it goes to the dead
	// letter topic. Zero turns that log off.
	MaxDeliveries uint32
}

// Reasons a transition sends no email.
const (
	reasonAlreadyHandled = "already handled"
	reasonStale          = "a later change was already handled"
	reasonNoEmail        = "no email for this change"
	reasonUnknown        = "workspace unknown"
	reasonOwnerNoEmail   = "owner has no email address"
)

// HandleTransition emails the workspace owner if the transition calls for it,
// then records the transition as handled. It returns an error, and records
// nothing, when a lookup or the send fails, so the transition can be retried.
func (h *Handler) HandleTransition(ctx context.Context, tr models.CreditStatusTransition) error {
	logger := zerolog.Ctx(ctx).With().
		Str("workspace", tr.Workspace).
		Str("uuid", tr.UUID).
		Str("previous_status", tr.PreviousStatus).
		Str("status", tr.Status).
		Logger()

	handled, err := h.Store.IsCreditStatusTransitionHandled(tr.UUID)
	if err != nil {
		return fmt.Errorf("checking whether transition %s is handled: %w", tr.UUID, err)
	}
	if handled {
		logger.Info().Str("reason", reasonAlreadyHandled).Msg("credit status transition sends no email")
		return nil
	}

	// A retried message can arrive after a later transition for the same
	// workspace. Its email would describe a status that no longer holds.
	latest, found, err := h.Store.LatestCreditStatusTransitionAt(tr.Workspace)
	if err != nil {
		return fmt.Errorf("finding the latest handled transition for workspace %s: %w", tr.Workspace, err)
	}
	if found && tr.At.Before(latest) {
		return h.recordWithoutEmail(tr, logger.Info(), reasonStale, nil)
	}

	kind := tr.EmailKind()
	if kind == models.CreditEmailNone {
		return h.recordWithoutEmail(tr, logger.Info(), reasonNoEmail, nil)
	}

	owner, err := FindOwner(h.Workspaces, h.Users, tr.Workspace)
	switch {
	case errors.Is(err, ErrWorkspaceUnknown):
		return h.recordWithoutEmail(tr, logger.Warn(), reasonUnknown, err)
	case errors.Is(err, ErrOwnerHasNoEmail):
		return h.recordWithoutEmail(tr, logger.Warn(), reasonOwnerNoEmail, err)
	case err != nil:
		return fmt.Errorf("finding the owner of workspace %s: %w", tr.Workspace, err)
	}

	subject, body, err := h.Templates.Render(kind, tr, h.Settings)
	if err != nil {
		return fmt.Errorf("filling in the %s email for transition %s: %w", kind, tr.UUID, err)
	}

	emailLogger := logger.With().
		Str("email", string(kind)).
		Str("username", owner.Username).
		Str("subject", subject).
		Logger()

	if h.SendEmails {
		if err := h.Sender.Send(ctx, h.From, owner.Email, subject, body); err != nil {
			emailLogger.Error().Err(err).Bool("sent", false).Msg("credit status email failed to send")
			return fmt.Errorf("sending the %s email for transition %s: %w", kind, tr.UUID, err)
		}
	}

	emailLogger.Info().Bool("sent", h.SendEmails).Msg("credit status email")
	logger.Debug().Str("email", string(kind)).Str("body", body).Msg("credit status email body")

	// If the send succeeded but recording fails, the message is redelivered
	// and the email goes again. Recording only after a send means an email is
	// never lost; a rare duplicate is the accepted cost.
	outcome := models.CreditStatusOutcome{Email: kind, Username: owner.Username, Sent: h.SendEmails}
	if err := h.Store.RecordCreditStatusTransition(tr, outcome); err != nil {
		return fmt.Errorf("recording transition %s as handled: %w", tr.UUID, err)
	}
	return nil
}

// recordWithoutEmail logs why a transition sends no email and records it as handled.
func (h *Handler) recordWithoutEmail(tr models.CreditStatusTransition, event *zerolog.Event, reason string, cause error) error {
	if cause != nil {
		event = event.Err(cause)
	}
	event.Str("reason", reason).Msg("credit status transition sends no email")

	if err := h.Store.RecordCreditStatusTransition(tr, models.CreditStatusOutcome{}); err != nil {
		return fmt.Errorf("recording transition %s as handled: %w", tr.UUID, err)
	}
	return nil
}

// Acker acknowledges Pulsar messages.
type Acker interface {
	Ack(msg pulsar.Message)
	Nack(msg pulsar.Message)
}

// Process handles one Pulsar message. A message that cannot be parsed, or has
// a status this version does not know, is logged and acknowledged without
// being recorded, so it can be resent once the consumer understands it. A
// failed lookup, send or record is negatively acknowledged so Pulsar retries.
func (h *Handler) Process(ctx context.Context, acker Acker, msg pulsar.Message) {
	logger := zerolog.Ctx(ctx)

	tr, err := models.ParseCreditStatusTransition(msg.Payload())
	if err != nil {
		logger.Error().Err(err).
			Str("key", msg.Key()).
			Str("payload", string(msg.Payload())).
			Msg("discarding credit status message")
		acker.Ack(msg)
		return
	}

	if err := h.HandleTransition(ctx, tr); err != nil {
		event := logger.Error().Err(err).
			Str("workspace", tr.Workspace).
			Str("uuid", tr.UUID).
			Uint32("redelivery_count", msg.RedeliveryCount())
		if h.isLastDelivery(msg) {
			// The Pulsar client logs the hand-off to the dead letter topic
			// only at debug level, so say it here.
			event.Msg("failed to handle credit status transition on its last delivery, sending it to the dead letter topic")
		} else {
			event.Msg("failed to handle credit status transition, will retry")
		}
		acker.Nack(msg)
		return
	}

	acker.Ack(msg)
}

// isLastDelivery reports whether a failure now sends the message to the dead
// letter topic. The first delivery has a redelivery count of 0, so the last
// one the handler sees has MaxDeliveries-1.
func (h *Handler) isLastDelivery(msg pulsar.Message) bool {
	return h.MaxDeliveries > 0 && msg.RedeliveryCount()+1 >= h.MaxDeliveries
}
