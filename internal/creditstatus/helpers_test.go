package creditstatus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	ws_manager "github.com/EO-DataHub/eodhp-workspace-manager/models"
	"github.com/EO-DataHub/eodhp-workspace-services/api/services"
	"github.com/EO-DataHub/eodhp-workspace-services/db"
	"github.com/EO-DataHub/eodhp-workspace-services/emails"
	"github.com/EO-DataHub/eodhp-workspace-services/models"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The real database and Keycloak client must fit the interfaces the handler uses.
var (
	_ Store           = (*db.WorkspaceDB)(nil)
	_ WorkspaceGetter = (*db.WorkspaceDB)(nil)
	_ UserGetter      = (*services.KeycloakClient)(nil)
)

const (
	testFrom       = "platform@account-verification.example.com"
	testCreditsURL = "https://hub.example/#/accounting/credits"
)

var errLookup = errors.New("connection refused")

// newKeycloak serves Keycloak's user search for the given username -> email map.
// With fail set, every request gets a 500.
func newKeycloak(t *testing.T, users map[string]string, fail bool) *services.KeycloakClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		username := r.URL.Query().Get("username")
		found := []models.User{}
		if email, ok := users[username]; ok {
			found = append(found, models.User{ID: "id-" + username, Username: username, Email: email})
		}
		_ = json.NewEncoder(w).Encode(found)
	}))
	t.Cleanup(server.Close)

	kc := services.NewKeycloakClient(server.URL, "client", "secret", "test")
	kc.Token = "token"
	return kc
}

type fakeWorkspaces struct {
	workspaces map[string]*ws_manager.WorkspaceSettings
	err        error
}

func (f *fakeWorkspaces) GetWorkspace(name string) (*ws_manager.WorkspaceSettings, error) {
	if f.err != nil {
		return nil, f.err
	}
	ws, ok := f.workspaces[name]
	if !ok {
		return nil, db.ErrWorkspaceNotFound
	}
	return ws, nil
}

func workspacesOwnedBy(owner string) *fakeWorkspaces {
	return &fakeWorkspaces{workspaces: map[string]*ws_manager.WorkspaceSettings{
		"alpha-ws": {Name: "alpha-ws", Owner: owner, Status: "Available"},
	}}
}

type fakeStore struct {
	handled   map[string]models.CreditStatusOutcome
	latest    map[string]time.Time // latest recorded `at` per workspace
	isErr     error
	latestErr error
	recordErr error
	records   int
}

func newFakeStore() *fakeStore {
	return &fakeStore{handled: map[string]models.CreditStatusOutcome{}, latest: map[string]time.Time{}}
}

func (s *fakeStore) IsCreditStatusTransitionHandled(id string) (bool, error) {
	if s.isErr != nil {
		return false, s.isErr
	}
	_, ok := s.handled[id]
	return ok, nil
}

func (s *fakeStore) LatestCreditStatusTransitionAt(workspace string) (time.Time, bool, error) {
	if s.latestErr != nil {
		return time.Time{}, false, s.latestErr
	}
	at, ok := s.latest[workspace]
	return at, ok, nil
}

func (s *fakeStore) RecordCreditStatusTransition(tr models.CreditStatusTransition, outcome models.CreditStatusOutcome) error {
	if s.recordErr != nil {
		return s.recordErr
	}
	s.records++
	s.handled[tr.UUID] = outcome
	if latest, ok := s.latest[tr.Workspace]; !ok || tr.At.After(latest) {
		s.latest[tr.Workspace] = tr.At
	}
	return nil
}

type sentEmail struct{ from, to, subject, body string }

type fakeSender struct {
	sent []sentEmail
	err  error
}

func (s *fakeSender) Send(ctx context.Context, from, to, subject, body string) error {
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, sentEmail{from, to, subject, body})
	return nil
}

func transition(id, previous, status string) models.CreditStatusTransition {
	allowance := "50"
	return models.CreditStatusTransition{
		UUID:           id,
		Workspace:      "alpha-ws",
		PreviousStatus: previous,
		Status:         status,
		Balance:        "-12.5",
		Allowance:      &allowance,
		At:             time.Date(2026, 12, 3, 14, 5, 0, 0, time.UTC),
	}
}

// newHandler wires a handler whose workspace alpha-ws is owned by alice (alice@example.com).
func newHandler(t *testing.T, store Store, sender emails.Sender, sendEmails bool) *Handler {
	t.Helper()
	tmpl, err := emails.LoadTemplates()
	require.NoError(t, err)
	return &Handler{
		Store:      store,
		Workspaces: workspacesOwnedBy("alice"),
		Users:      newKeycloak(t, map[string]string{"alice": "alice@example.com"}, false),
		Sender:     sender,
		Templates:  tmpl,
		From:       testFrom,
		Settings:   emails.Settings{HelpdeskEmail: "help@example.com", CreditsURL: testCreditsURL},
		SendEmails: sendEmails,
	}
}

// logContext returns a context carrying a JSON logger at the given level, and the buffer it writes to.
func logContext(level zerolog.Level) (context.Context, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := zerolog.New(&buf).Level(level)
	return logger.WithContext(context.Background()), &buf
}

// hasLogEntry reports whether one log entry at one of the levels has, for each pattern,
// some field whose value matches it.
func hasLogEntry(t *testing.T, buf *bytes.Buffer, levels []string, patterns ...string) bool {
	t.Helper()
	for _, line := range bytes.Split(buf.Bytes(), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var entry map[string]any
		require.NoError(t, json.Unmarshal(line, &entry))

		levelOK := false
		for _, l := range levels {
			if entry["level"] == l {
				levelOK = true
			}
		}
		if !levelOK {
			continue
		}

		all := true
		for _, p := range patterns {
			re := regexp.MustCompile(p)
			matched := false
			for _, v := range entry {
				if re.MatchString(fmt.Sprint(v)) {
					matched = true
					break
				}
			}
			if !matched {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

func literal(s string) string { return "^" + regexp.QuoteMeta(s) + "$" }

func regexpQuote(s string) string { return regexp.QuoteMeta(s) }

func logContextInfo() context.Context {
	ctx, _ := logContext(zerolog.InfoLevel)
	return ctx
}
