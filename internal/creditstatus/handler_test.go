package creditstatus

import (
	"errors"
	"testing"
	"time"

	"github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleTransition(t *testing.T) {
	t.Run("a successful send is recorded as handled and logged", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		ctx, logs := logContext(zerolog.InfoLevel)

		err := newHandler(t, store, sender, true).HandleTransition(ctx, transition("u-1", "in_credit", "in_allowance"))
		require.NoError(t, err)

		require.Len(t, sender.sent, 1)
		assert.Equal(t, testFrom, sender.sent[0].from)
		assert.Equal(t, "alice@example.com", sender.sent[0].to)
		assert.Equal(t, "EO DataHub: alpha-ws has run out of credits", sender.sent[0].subject)
		assert.Contains(t, sender.sent[0].body, testCreditsURL)

		require.Contains(t, store.handled, "u-1")
		assert.Equal(t, models.CreditStatusOutcome{Email: models.CreditEmailBelowZero, Username: "alice", Sent: true}, store.handled["u-1"])

		assert.True(t, hasLogEntry(t, logs, []string{"info"},
			literal("alpha-ws"), literal("u-1"), `(?i)below.?zero`, literal("alice"),
			literal("EO DataHub: alpha-ws has run out of credits"), literal("true")),
			"info log with workspace, uuid, kind, username, subject and sent:\n%s", logs)
		assert.NotContains(t, logs.String(), "alice@example.com", "the owner's email address is not logged")
		assert.NotContains(t, logs.String(), testCreditsURL, "the body is only logged at debug level")
	})

	t.Run("the body is logged at debug level", func(t *testing.T) {
		ctx, logs := logContext(zerolog.DebugLevel)

		err := newHandler(t, newFakeStore(), &fakeSender{}, true).HandleTransition(ctx, transition("u-1", "in_allowance", "overdrawn"))
		require.NoError(t, err)
		assert.True(t, hasLogEntry(t, logs, []string{"debug"}, regexpQuote(testCreditsURL)), "debug log with the body:\n%s", logs)
	})

	t.Run("a handled uuid sends nothing", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		store.handled["u-1"] = models.CreditStatusOutcome{Email: models.CreditEmailBelowZero, Username: "alice", Sent: true}
		ctx, logs := logContext(zerolog.InfoLevel)

		err := newHandler(t, store, sender, true).HandleTransition(ctx, transition("u-1", "in_credit", "in_allowance"))
		require.NoError(t, err)
		assert.Empty(t, sender.sent)
		assert.True(t, hasLogEntry(t, logs, []string{"info"}, literal("u-1"), `(?i)already handled`), "logs the reason:\n%s", logs)
	})

	t.Run("a transition older than one already handled for the workspace sends nothing and is recorded", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		newer := transition("u-2", "in_allowance", "overdrawn")
		newer.At = newer.At.Add(time.Hour)
		require.NoError(t, newHandler(t, store, sender, true).HandleTransition(logContextInfo(), newer))
		require.Len(t, sender.sent, 1)

		ctx, logs := logContext(zerolog.InfoLevel)
		h := newHandler(t, store, sender, true)
		h.Workspaces = &fakeWorkspaces{err: errLookup} // any owner lookup would fail the call
		h.Users = newKeycloak(t, nil, true)

		require.NoError(t, h.HandleTransition(ctx, transition("u-1", "in_credit", "in_allowance")))
		assert.Len(t, sender.sent, 1, "the stale transition sends nothing")
		require.Contains(t, store.handled, "u-1")
		assert.Equal(t, models.CreditStatusOutcome{}, store.handled["u-1"])
		assert.True(t, hasLogEntry(t, logs, []string{"info"},
			literal("alpha-ws"), literal("u-1"), `(?i)a later change was already handled`), "logs the reason:\n%s", logs)
	})

	t.Run("a transition not older than the latest handled for its workspace still sends", func(t *testing.T) {
		at := transition("u-2", "in_credit", "in_allowance").At
		for name, latest := range map[string]map[string]time.Time{
			"newer than the workspace's latest":            {"alpha-ws": at.Add(-time.Hour)},
			"at the same time as the workspace's latest":   {"alpha-ws": at},
			"older than another workspace's latest change": {"beta-ws": at.Add(time.Hour)},
		} {
			t.Run(name, func(t *testing.T) {
				store, sender := newFakeStore(), &fakeSender{}
				store.latest = latest

				require.NoError(t, newHandler(t, store, sender, true).HandleTransition(logContextInfo(), transition("u-2", "in_credit", "in_allowance")))
				assert.Len(t, sender.sent, 1)
				assert.True(t, store.handled["u-2"].Sent)
			})
		}
	})

	t.Run("a handled uuid is reported as already handled before the latest change is read", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		store.handled["u-1"] = models.CreditStatusOutcome{}
		store.latestErr = errLookup
		ctx, logs := logContext(zerolog.InfoLevel)

		require.NoError(t, newHandler(t, store, sender, true).HandleTransition(ctx, transition("u-1", "in_credit", "in_allowance")))
		assert.Empty(t, sender.sent)
		assert.True(t, hasLogEntry(t, logs, []string{"info"}, literal("u-1"), `(?i)already handled`), "logs the reason:\n%s", logs)
		assert.False(t, hasLogEntry(t, logs, []string{"info"}, `(?i)later change`), "not reported as stale:\n%s", logs)
	})

	t.Run("outcomes with no email are recorded as handled and logged", func(t *testing.T) {
		unknownWorkspace := transition("u-1", "in_credit", "overdrawn")
		unknownWorkspace.Workspace = "no-such-ws"

		for name, c := range map[string]struct {
			tr       models.CreditStatusTransition
			setup    func(h *Handler)
			level    string
			patterns []string
		}{
			"no email for this change": {
				tr:       transition("u-1", "overdrawn", "in_allowance"),
				level:    "info",
				patterns: []string{literal("alpha-ws"), literal("u-1"), `(?i)no email`},
			},
			"unknown workspace": {
				tr:       unknownWorkspace,
				level:    "warn",
				patterns: []string{literal("no-such-ws"), literal("u-1"), `(?i)unknown|not found`},
			},
			"owner has no email": {
				tr:       transition("u-1", "in_credit", "overdrawn"),
				setup:    func(h *Handler) { h.Users = newKeycloak(t, map[string]string{"alice": ""}, false) },
				level:    "warn",
				patterns: []string{literal("alpha-ws"), literal("u-1"), `(?i)no email`},
			},
		} {
			t.Run(name, func(t *testing.T) {
				store, sender := newFakeStore(), &fakeSender{}
				ctx, logs := logContext(zerolog.InfoLevel)
				h := newHandler(t, store, sender, true)
				if c.setup != nil {
					c.setup(h)
				}

				require.NoError(t, h.HandleTransition(ctx, c.tr))
				assert.Empty(t, sender.sent)
				require.Contains(t, store.handled, "u-1")
				assert.Equal(t, models.CreditStatusOutcome{Email: models.CreditEmailNone, Sent: false}, store.handled["u-1"])
				assert.True(t, hasLogEntry(t, logs, []string{c.level}, c.patterns...), "logs the reason:\n%s", logs)
			})
		}
	})

	t.Run("failed sends and lookups are not recorded and return an error", func(t *testing.T) {
		for name, setup := range map[string]func(h *Handler, store *fakeStore, sender *fakeSender){
			"send":                   func(h *Handler, store *fakeStore, sender *fakeSender) { sender.err = errors.New("SES throttled") },
			"database handled check": func(h *Handler, store *fakeStore, sender *fakeSender) { store.isErr = errLookup },
			"database latest change": func(h *Handler, store *fakeStore, sender *fakeSender) { store.latestErr = errLookup },
			"database workspace":     func(h *Handler, store *fakeStore, sender *fakeSender) { h.Workspaces = &fakeWorkspaces{err: errLookup} },
			"keycloak":               func(h *Handler, store *fakeStore, sender *fakeSender) { h.Users = newKeycloak(t, nil, true) },
		} {
			t.Run(name, func(t *testing.T) {
				store, sender := newFakeStore(), &fakeSender{}
				h := newHandler(t, store, sender, true)
				setup(h, store, sender)

				assert.Error(t, h.HandleTransition(logContextInfo(), transition("u-1", "in_credit", "overdrawn")))
				assert.Empty(t, sender.sent)
				assert.Empty(t, store.handled)
			})
		}
	})

	t.Run("with sendEmails off nothing is sent and it is recorded as not sent", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		ctx, logs := logContext(zerolog.InfoLevel)

		err := newHandler(t, store, sender, false).HandleTransition(ctx, transition("u-1", "in_credit", "overdrawn"))
		require.NoError(t, err)
		assert.Empty(t, sender.sent)
		require.Contains(t, store.handled, "u-1")
		assert.Equal(t, models.CreditEmailPastAllowance, store.handled["u-1"].Email)
		assert.False(t, store.handled["u-1"].Sent)
		assert.True(t, hasLogEntry(t, logs, []string{"info"},
			literal("alpha-ws"), literal("u-1"), `(?i)past`, literal("alice"),
			literal("EO DataHub: alpha-ws is past its credit allowance"), literal("false")),
			"logs the email it would send:\n%s", logs)
	})

	t.Run("a transition handled while sendEmails was off is not emailed after switch-on", func(t *testing.T) {
		store, sender := newFakeStore(), &fakeSender{}
		tr := transition("u-1", "in_credit", "overdrawn")

		require.NoError(t, newHandler(t, store, sender, false).HandleTransition(logContextInfo(), tr))
		require.NoError(t, newHandler(t, store, sender, true).HandleTransition(logContextInfo(), tr))
		assert.Empty(t, sender.sent)

		require.NoError(t, newHandler(t, store, sender, true).HandleTransition(logContextInfo(), transition("u-2", "in_allowance", "overdrawn")))
		assert.Len(t, sender.sent, 1, "transitions after switch-on are emailed")
	})
}
