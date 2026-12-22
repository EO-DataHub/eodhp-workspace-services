// Package creditstatus turns workspace credit status transitions into emails
// to the workspace owner.
package creditstatus

import (
	"errors"
	"fmt"

	ws_manager "github.com/EO-DataHub/eodhp-workspace-manager/models"
	"github.com/EO-DataHub/eodhp-workspace-services/api/services"
	"github.com/EO-DataHub/eodhp-workspace-services/db"
	"github.com/EO-DataHub/eodhp-workspace-services/models"
)

var (
	// ErrWorkspaceUnknown means the workspace does not exist or is Unavailable.
	ErrWorkspaceUnknown = errors.New("workspace unknown")

	// ErrOwnerHasNoEmail means the owner has no email address in Keycloak,
	// or is no longer in Keycloak.
	ErrOwnerHasNoEmail = errors.New("owner has no email address")
)

// WorkspaceGetter looks up a workspace by name.
type WorkspaceGetter interface {
	GetWorkspace(name string) (*ws_manager.WorkspaceSettings, error)
}

// UserGetter looks up a user by username.
type UserGetter interface {
	GetUser(username string) (*models.User, error)
}

// FindOwner returns the owner of the named workspace, with their email address.
// Errors other than ErrWorkspaceUnknown and ErrOwnerHasNoEmail are failed
// lookups, which may succeed if tried again.
func FindOwner(workspaces WorkspaceGetter, users UserGetter, name string) (*models.User, error) {
	ws, err := workspaces.GetWorkspace(name)
	if errors.Is(err, db.ErrWorkspaceNotFound) {
		return nil, fmt.Errorf("%w: %s", ErrWorkspaceUnknown, name)
	}
	if err != nil {
		return nil, fmt.Errorf("looking up workspace %s: %w", name, err)
	}
	// db.GetWorkspace already leaves out Unavailable workspaces; this check
	// guards fakes and other WorkspaceGetter implementations.
	if ws == nil || ws.Status == "Unavailable" {
		return nil, fmt.Errorf("%w: %s", ErrWorkspaceUnknown, name)
	}
	if ws.Owner == "" {
		return nil, fmt.Errorf("%w: workspace %s has no owner", ErrOwnerHasNoEmail, name)
	}

	user, err := users.GetUser(ws.Owner)
	if errors.Is(err, services.ErrUserNotFound) {
		return nil, fmt.Errorf("%w: user %s is not in Keycloak", ErrOwnerHasNoEmail, ws.Owner)
	}
	if err != nil {
		return nil, fmt.Errorf("looking up user %s: %w", ws.Owner, err)
	}
	if user == nil || user.Email == "" {
		return nil, fmt.Errorf("%w: user %s", ErrOwnerHasNoEmail, ws.Owner)
	}
	return user, nil
}
