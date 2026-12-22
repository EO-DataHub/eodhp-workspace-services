package creditstatus

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EO-DataHub/eodhp-workspace-services/emails"
	"github.com/apache/pulsar-client-go/pulsar"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeMessage struct {
	pulsar.Message
	payload      []byte
	redeliveries uint32
}

func (m fakeMessage) Payload() []byte               { return m.payload }
func (m fakeMessage) Key() string                   { return "alpha-ws" }
func (m fakeMessage) ID() pulsar.MessageID          { return pulsar.EarliestMessageID() }
func (m fakeMessage) RedeliveryCount() uint32       { return m.redeliveries }
func (m fakeMessage) Properties() map[string]string { return nil }
func (m fakeMessage) PublishTime() time.Time        { return time.Now() }
func (m fakeMessage) Topic() string {
	return "persistent://public/default/workspace-credit-status-transitions"
}

type fakeAcker struct{ acked, nacked int }

func (a *fakeAcker) Ack(pulsar.Message)  { a.acked++ }
func (a *fakeAcker) Nack(pulsar.Message) { a.nacked++ }

type mockSES struct {
	inputs []*sesv2.SendEmailInput
	err    error
}

func (m *mockSES) SendEmail(ctx context.Context, input *sesv2.SendEmailInput, optFns ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.inputs = append(m.inputs, input)
	return &sesv2.SendEmailOutput{}, nil
}

const belowZeroMessage = `{"uuid":"u-1","workspace":"alpha-ws","status":"in_allowance","previous_status":"in_credit","balance":"-12.5","allowance":"50","at":"2026-12-03T14:05:00Z"}`

type processRun struct {
	acker *fakeAcker
	store *fakeStore
	ses   *mockSES
	logs  string
}

// process runs one message through a handler that sends through SES. setup can change the handler first.
func process(t *testing.T, payload string, store *fakeStore, ses *mockSES, setup func(h *Handler)) processRun {
	t.Helper()
	h := newHandler(t, store, &emails.SESSender{Client: ses}, true)
	if setup != nil {
		setup(h)
	}
	ctx, logs := logContext(zerolog.InfoLevel)
	acker := &fakeAcker{}

	h.Process(ctx, acker, fakeMessage{payload: []byte(payload)})

	return processRun{acker: acker, store: store, ses: ses, logs: logs.String()}
}

func assertAcked(t *testing.T, run processRun) {
	t.Helper()
	assert.Equal(t, 1, run.acker.acked, "acknowledged")
	assert.Equal(t, 0, run.acker.nacked, "not negatively acknowledged")
}

func assertNacked(t *testing.T, run processRun) {
	t.Helper()
	assert.Equal(t, 0, run.acker.acked, "not acknowledged")
	assert.Equal(t, 1, run.acker.nacked, "negatively acknowledged")
}

func TestProcessMessage(t *testing.T) {
	t.Run("an email is sent as plain text from the service address to the owner and acknowledged", func(t *testing.T) {
		run := process(t, belowZeroMessage, newFakeStore(), &mockSES{}, nil)

		assertAcked(t, run)
		require.Len(t, run.ses.inputs, 1)
		in := run.ses.inputs[0]
		assert.Equal(t, testFrom, *in.FromEmailAddress)
		assert.Equal(t, []string{"alice@example.com"}, in.Destination.ToAddresses)
		assert.Equal(t, "EO DataHub: alpha-ws has run out of credits", *in.Content.Simple.Subject.Data)
		require.NotNil(t, in.Content.Simple.Body.Text)
		assert.Contains(t, *in.Content.Simple.Body.Text.Data, testCreditsURL)
		assert.Nil(t, in.Content.Simple.Body.Html, "plain text only")
		assert.True(t, run.store.handled["u-1"].Sent)
	})

	t.Run("bad or incomplete messages are logged and acknowledged without recording", func(t *testing.T) {
		for name, payload := range map[string]string{
			"bad JSON":                `{"uuid":`,
			"missing uuid":            `{"workspace":"alpha-ws","status":"overdrawn","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
			"unknown status":          `{"uuid":"u-1","workspace":"alpha-ws","status":"suspended","previous_status":"in_credit","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
			"unknown previous_status": `{"uuid":"u-1","workspace":"alpha-ws","status":"overdrawn","previous_status":"suspended","balance":"-1","allowance":null,"at":"2026-12-03T14:05:00Z"}`,
		} {
			t.Run(name, func(t *testing.T) {
				run := process(t, payload, newFakeStore(), &mockSES{}, nil)

				assertAcked(t, run)
				assert.Empty(t, run.ses.inputs)
				assert.Zero(t, run.store.records)
				assert.Contains(t, run.logs, `"level":"error"`)
			})
		}
	})

	t.Run("handled outcomes with no email are acknowledged and recorded", func(t *testing.T) {
		cases := map[string]struct {
			payload string
			setup   func(h *Handler)
		}{
			"no email for this change": {
				payload: `{"uuid":"u-1","workspace":"alpha-ws","status":"in_allowance","previous_status":"overdrawn","balance":"-12.5","allowance":"50","at":"2026-12-03T14:05:00Z"}`,
			},
			"unknown workspace": {
				payload: `{"uuid":"u-1","workspace":"no-such-ws","status":"overdrawn","previous_status":"in_credit","balance":"-60","allowance":"50","at":"2026-12-03T14:05:00Z"}`,
			},
			"owner has no email": {
				payload: belowZeroMessage,
				setup:   func(h *Handler) { h.Users = newKeycloak(t, map[string]string{"alice": ""}, false) },
			},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				run := process(t, c.payload, newFakeStore(), &mockSES{}, c.setup)

				assertAcked(t, run)
				assert.Empty(t, run.ses.inputs)
				assert.Contains(t, run.store.handled, "u-1")
			})
		}
	})

	t.Run("an already handled message is acknowledged and sends nothing", func(t *testing.T) {
		store := newFakeStore()
		first := process(t, belowZeroMessage, store, &mockSES{}, nil)
		assertAcked(t, first)

		again := process(t, belowZeroMessage, store, &mockSES{}, nil)
		assertAcked(t, again)
		assert.Empty(t, again.ses.inputs)
	})

	t.Run("a failed send is negatively acknowledged and not recorded", func(t *testing.T) {
		run := process(t, belowZeroMessage, newFakeStore(), &mockSES{err: errors.New("SES throttled")}, nil)

		assertNacked(t, run)
		assert.NotContains(t, run.store.handled, "u-1")
	})

	t.Run("a failure on the last delivery logs an error naming the dead letter topic", func(t *testing.T) {
		for redeliveries, last := range map[uint32]bool{0: false, 8: false, 9: true} {
			h := newHandler(t, newFakeStore(), &emails.SESSender{Client: &mockSES{err: errors.New("SES throttled")}}, true)
			h.MaxDeliveries = 10
			ctx, logs := logContext(zerolog.InfoLevel)
			acker := &fakeAcker{}

			h.Process(ctx, acker, fakeMessage{payload: []byte(belowZeroMessage), redeliveries: redeliveries})

			assert.Equal(t, 1, acker.nacked, "negatively acknowledged after %d redeliveries", redeliveries)
			assert.Equal(t, last, hasLogEntry(t, logs, []string{"error"}, `dead letter topic`, literal("u-1")),
				"dead letter error after %d redeliveries:\n%s", redeliveries, logs)
			assert.Equal(t, !last, hasLogEntry(t, logs, []string{"error"}, `will retry`, literal("u-1")),
				"will retry after %d redeliveries:\n%s", redeliveries, logs)
		}
	})

	t.Run("failed lookups are negatively acknowledged and not recorded", func(t *testing.T) {
		brokenDB := newFakeStore()
		brokenDB.isErr = errLookup

		for name, c := range map[string]struct {
			store *fakeStore
			setup func(h *Handler)
		}{
			"database handled check": {store: brokenDB},
			"database workspace":     {store: newFakeStore(), setup: func(h *Handler) { h.Workspaces = &fakeWorkspaces{err: errLookup} }},
			"keycloak":               {store: newFakeStore(), setup: func(h *Handler) { h.Users = newKeycloak(t, nil, true) }},
		} {
			t.Run(name, func(t *testing.T) {
				run := process(t, belowZeroMessage, c.store, &mockSES{}, c.setup)

				assertNacked(t, run)
				assert.Empty(t, run.ses.inputs)
				assert.Empty(t, run.store.handled)
			})
		}
	})

	t.Run("with sendEmails off the message is acknowledged and recorded as not sent", func(t *testing.T) {
		run := process(t, belowZeroMessage, newFakeStore(), &mockSES{}, func(h *Handler) { h.SendEmails = false })

		assertAcked(t, run)
		assert.Empty(t, run.ses.inputs)
		require.Contains(t, run.store.handled, "u-1")
		assert.False(t, run.store.handled["u-1"].Sent)
	})
}
