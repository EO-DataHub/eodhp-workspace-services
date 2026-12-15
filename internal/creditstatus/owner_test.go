package creditstatus

import (
	"errors"
	"testing"

	ws_manager "github.com/EO-DataHub/eodhp-workspace-manager/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindOwner(t *testing.T) {
	t.Run("owner with an email", func(t *testing.T) {
		users := newKeycloak(t, map[string]string{"alice": "alice@example.com"}, false)

		owner, err := FindOwner(workspacesOwnedBy("alice"), users, "alpha-ws")
		require.NoError(t, err)
		require.NotNil(t, owner)
		assert.Equal(t, "alice", owner.Username)
		assert.Equal(t, "alice@example.com", owner.Email)
	})

	t.Run("owner with no email", func(t *testing.T) {
		users := newKeycloak(t, map[string]string{"alice": ""}, false)

		_, err := FindOwner(workspacesOwnedBy("alice"), users, "alpha-ws")
		assert.ErrorIs(t, err, ErrOwnerHasNoEmail)
	})

	t.Run("owner no longer in Keycloak", func(t *testing.T) {
		users := newKeycloak(t, map[string]string{}, false)

		_, err := FindOwner(workspacesOwnedBy("alice"), users, "alpha-ws")
		assert.ErrorIs(t, err, ErrOwnerHasNoEmail)
	})

	t.Run("unknown or unavailable workspace", func(t *testing.T) {
		users := newKeycloak(t, map[string]string{"alice": "alice@example.com"}, false)

		_, err := FindOwner(workspacesOwnedBy("alice"), users, "no-such-ws")
		assert.ErrorIs(t, err, ErrWorkspaceUnknown)

		unavailable := &fakeWorkspaces{workspaces: map[string]*ws_manager.WorkspaceSettings{
			"alpha-ws": {Name: "alpha-ws", Owner: "alice", Status: "Unavailable"},
		}}
		_, err = FindOwner(unavailable, users, "alpha-ws")
		assert.ErrorIs(t, err, ErrWorkspaceUnknown)
	})

	t.Run("lookup errors are passed on", func(t *testing.T) {
		goodUsers := newKeycloak(t, map[string]string{"alice": "alice@example.com"}, false)
		_, err := FindOwner(&fakeWorkspaces{err: errLookup}, goodUsers, "alpha-ws")
		assertLookupError(t, err)

		_, err = FindOwner(workspacesOwnedBy("alice"), newKeycloak(t, nil, true), "alpha-ws")
		assertLookupError(t, err)
	})
}

func assertLookupError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrOwnerHasNoEmail), "a failed lookup is not a missing email")
	assert.False(t, errors.Is(err, ErrWorkspaceUnknown), "a failed lookup is not an unknown workspace")
}
