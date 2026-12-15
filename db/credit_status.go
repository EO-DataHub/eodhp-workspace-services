package db

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	ws_services "github.com/EO-DataHub/eodhp-workspace-services/models"
)

// IsCreditStatusTransitionHandled reports whether the transition with this uuid
// has been recorded as handled.
func (db *WorkspaceDB) IsCreditStatusTransitionHandled(id string) (bool, error) {
	var handled bool
	err := db.DB.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM credit_status_transitions WHERE uuid = $1)`, id,
	).Scan(&handled)
	if err != nil {
		return false, fmt.Errorf("error checking credit status transition %s: %w", id, err)
	}
	return handled, nil
}

// RecordCreditStatusTransition records a transition as handled, with the email
// it called for and whether that email was sent. Recording a uuid again keeps
// the first record.
func (db *WorkspaceDB) RecordCreditStatusTransition(tr ws_services.CreditStatusTransition, outcome ws_services.CreditStatusOutcome) error {
	email := sql.NullString{String: string(outcome.Email), Valid: outcome.Email != ws_services.CreditEmailNone}
	recipient := sql.NullString{String: outcome.Recipient, Valid: outcome.Recipient != ""}

	_, err := db.DB.Exec(`
		INSERT INTO credit_status_transitions (uuid, workspace, status, previous_status, at, email, recipient, sent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (uuid) DO NOTHING`,
		tr.UUID, tr.Workspace, tr.Status, tr.PreviousStatus, tr.At, email, recipient, outcome.Sent)
	if err != nil {
		return fmt.Errorf("error recording credit status transition %s: %w", tr.UUID, err)
	}
	return nil
}

// LatestCreditStatusTransitionAt returns the time of the latest transition
// recorded for the workspace. It returns false when none is recorded.
func (db *WorkspaceDB) LatestCreditStatusTransitionAt(workspace string) (time.Time, bool, error) {
	var at time.Time
	err := db.DB.QueryRow(
		`SELECT at FROM credit_status_transitions WHERE workspace = $1 ORDER BY at DESC LIMIT 1`, workspace,
	).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("error finding the latest credit status transition for workspace %s: %w", workspace, err)
	}
	return at, true, nil
}
