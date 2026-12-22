//go:build integration

package db

import (
	"testing"
	"time"

	ws_services "github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecordCreditStatusTransition(t *testing.T) {
	wdb, _ := newIntegrationDB(t)

	id := uuid.NewString()
	t.Cleanup(func() { wdb.DB.Exec(`DELETE FROM credit_status_transitions WHERE uuid = $1`, id) })

	allowance := "50"
	tr := ws_services.CreditStatusTransition{
		UUID:           id,
		Workspace:      "ws-not-in-workspaces-table",
		PreviousStatus: "in_credit",
		Status:         "in_allowance",
		Balance:        "-12.5",
		Allowance:      &allowance,
		// Postgres keeps microseconds and rounds the rest
		At: time.Now().UTC().Truncate(time.Microsecond),
	}
	outcome := ws_services.CreditStatusOutcome{Email: ws_services.CreditEmailBelowZero, Username: "alice", Sent: true}

	handled, err := wdb.IsCreditStatusTransitionHandled(id)
	require.NoError(t, err)
	assert.False(t, handled, "an unrecorded uuid is not handled")

	require.NoError(t, wdb.RecordCreditStatusTransition(tr, outcome))

	handled, err = wdb.IsCreditStatusTransitionHandled(id)
	require.NoError(t, err)
	assert.True(t, handled, "a recorded uuid is handled")

	require.NoError(t, wdb.RecordCreditStatusTransition(tr, outcome), "recording twice does not fail")

	var rows int
	require.NoError(t, wdb.DB.QueryRow(`SELECT count(*) FROM credit_status_transitions WHERE uuid = $1`, id).Scan(&rows))
	assert.Equal(t, 1, rows)

	var at time.Time
	require.NoError(t, wdb.DB.QueryRow(`SELECT at FROM credit_status_transitions WHERE uuid = $1`, id).Scan(&at))
	assert.True(t, tr.At.Equal(at), "stores the transition's time, got %s want %s", at, tr.At)
}

func TestLatestCreditStatusTransitionAt(t *testing.T) {
	wdb, _ := newIntegrationDB(t)

	workspace, other := "ws-"+uuid.NewString()[:8], "ws-"+uuid.NewString()[:8]
	t.Cleanup(func() {
		wdb.DB.Exec(`DELETE FROM credit_status_transitions WHERE workspace IN ($1, $2)`, workspace, other)
	})

	record := func(ws string, at time.Time) {
		t.Helper()
		tr := ws_services.CreditStatusTransition{
			UUID: uuid.NewString(), Workspace: ws, PreviousStatus: "in_credit", Status: "in_allowance", Balance: "-1", At: at,
		}
		require.NoError(t, wdb.RecordCreditStatusTransition(tr, ws_services.CreditStatusOutcome{}))
	}

	_, found, err := wdb.LatestCreditStatusTransitionAt(workspace)
	require.NoError(t, err)
	assert.False(t, found, "a workspace with no recorded transitions has no latest change")

	base := time.Date(2026, 12, 3, 14, 5, 0, 0, time.UTC)
	record(workspace, base.Add(time.Hour))
	record(workspace, base.Add(3*time.Hour)) // the latest, recorded in the middle
	record(workspace, base.Add(2*time.Hour))
	record(other, base.Add(5*time.Hour))

	latest, found, err := wdb.LatestCreditStatusTransitionAt(workspace)
	require.NoError(t, err)
	require.True(t, found)
	assert.True(t, base.Add(3*time.Hour).Equal(latest), "latest of the workspace's own transitions, got %s", latest)
}
