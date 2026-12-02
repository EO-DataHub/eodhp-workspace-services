package services

import (
	"encoding/json"
	"fmt"

	"net/http"

	ws_manager "github.com/EO-DataHub/eodhp-workspace-manager/models"
	"github.com/EO-DataHub/eodhp-workspace-services/api/middleware"
	"github.com/EO-DataHub/eodhp-workspace-services/db"
	"github.com/EO-DataHub/eodhp-workspace-services/internal/appconfig"
	"github.com/EO-DataHub/eodhp-workspace-services/internal/authn"
	"github.com/EO-DataHub/eodhp-workspace-services/internal/events"
	"github.com/gorilla/mux"
	"github.com/rs/zerolog"
)

type WorkspaceService struct {
	Config    *appconfig.Config
	DB        db.WorkspaceDBInterface
	Publisher events.Publisher
	KC        KeycloakClientInterface
}

// GetWorkspacesService retrieves all workspaces accessible to the authenticated user's groups.
func (svc *WorkspaceService) GetWorkspacesService(w http.ResponseWriter, r *http.Request) {

	logger := zerolog.Ctx(r.Context())

	// Extract groups the user is a member of from the claims
	claims, ok := r.Context().Value(middleware.ClaimsKey).(authn.Claims)
	if !ok {
		logger.Warn().Msg("Unauthorized request: missing claims")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	_, workspacesOwned := r.URL.Query()["owned"]
	_, workspacesAdmin := r.URL.Query()["admin"]

	var workspaces []ws_manager.WorkspaceSettings
	var err error
	if workspacesAdmin {
		// Retrieve workspaces the user owns or explicitly administers
		workspaces, err = svc.DB.GetAdminWorkspaces(claims.Username)
		if err != nil {
			logger.Error().Err(err).Msg("Database error retrieving workspaces")
			WriteResponse(w, http.StatusInternalServerError, nil)
			return
		}
	} else if workspacesOwned {
		// Retrieve workspaces owned by the user
		workspaces, err = svc.DB.GetOwnedWorkspaces(claims.Username)
		if err != nil {
			logger.Error().Err(err).Msg("Database error retrieving workspaces")
			WriteResponse(w, http.StatusInternalServerError, nil)
			return
		}
	} else {

		// Retrieve groups the user is a member of
		memberGroups, err := svc.KC.GetUserGroups(claims.Subject)
		if err != nil {
			logger.Error().Err(err).Str("user_id", claims.Subject).Msg("Failed to retrieve user groups")
			WriteResponse(w, http.StatusInternalServerError, nil)
		}

		// Retrieve workspaces assigned to these groups
		workspaces, err = svc.DB.GetUserWorkspaces(memberGroups)
		if err != nil {
			logger.Error().Err(err).Msg("Database error retrieving workspaces")
			WriteResponse(w, http.StatusInternalServerError, nil)
			return
		}
	}

	var result []ws_manager.WorkspaceSettings

	for _, ws := range workspaces {

		// If workspace scoped claim and the workspace name does not match, skip it
		if claims.Workspace != "" && ws.Name != claims.Workspace {
			continue
		}

		result = append(result, ws)
	}

	// If workspace scoped claim and no matching workspaces, return unauthorized
	if claims.Workspace != "" && len(result) == 0 {
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Return empty list if no matches
	if result == nil {
		result = []ws_manager.WorkspaceSettings{}
	}

	WriteResponse(w, http.StatusOK, result)

}

// GetWorkspaceService retrieves an individual workspace accessible to the authenticated user's groups.
func (svc *WorkspaceService) GetWorkspaceService(w http.ResponseWriter, r *http.Request) {

	logger := zerolog.Ctx(r.Context())

	// Extract groups the user is a member of from the claims
	claims, ok := r.Context().Value(middleware.ClaimsKey).(authn.Claims)
	if !ok {
		logger.Warn().Msg("Unauthorized request: missing claims")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Parse the workspace ID from the URL path
	workspaceID := mux.Vars(r)["workspace-id"]
	logger.Info().Str("workspace_id", workspaceID).Msg("Retrieving workspace")

	// Retrieve account associated with the user's username
	workspace, err := svc.DB.GetWorkspace(workspaceID)

	if err != nil {
		logger.Error().Err(err).Str("workspace_id", workspaceID).Msg("Database error retrieving workspace")
		WriteResponse(w, http.StatusNotFound, "Workspace does not exist.")
		return
	}

	// Get the groups from keycloak associated with the user
	memberGroups, err := svc.KC.GetUserGroups(claims.Subject)
	if err != nil {
		logger.Error().Err(err).Str("user_id", claims.Subject).Msg("Failed to retrieve user groups")
		WriteResponse(w, http.StatusInternalServerError, nil)
	}

	// Check if the account owner matches any of the claims member groups
	if !isMemberGroupAuthorized(workspace.Name, memberGroups) {
		logger.Warn().Str("workspace_id", workspaceID).Str("user", claims.Username).Msg("Access denied: user not in authorized groups")
		WriteResponse(w, http.StatusForbidden, nil)
		return
	}

	// If using a workspace scoped token, only return the workspace the token is scoped to
	if claims.Workspace != "" {
		if claims.Workspace == workspace.Name {
			WriteResponse(w, http.StatusOK, workspace)
			return
		}

		// If the workspace is not found, return unauthorized
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	WriteResponse(w, http.StatusOK, *workspace)
}

// CreateWorkspaceService handles creating a new workspace and publishing its creation event.
func (svc *WorkspaceService) CreateWorkspaceService(w http.ResponseWriter, r *http.Request) {

	logger := zerolog.Ctx(r.Context())

	// Extract the claims to get the users KC ID
	claims, ok := r.Context().Value(middleware.ClaimsKey).(authn.Claims)
	if !ok {
		logger.Warn().Msg("Unauthorized request: missing claims")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Workspace Scoped tokens not authorized to create a workspace
	if claims.Workspace != "" {
		logger.Warn().Msg("Unauthorized request: workspace scoped token")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Decode the request body into a Workspace struct
	var wsSettings ws_manager.WorkspaceSettings
	if err := json.NewDecoder(r.Body).Decode(&wsSettings); err != nil {
		logger.Warn().Err(err).Msg("Invalid request payload")
		WriteResponse(w, http.StatusBadRequest, nil)
		return
	}

	// Look up the account the workspace will be billed to
	accountOwner, accountStatus, accountFound, err := svc.DB.GetAccountOwnerAndStatus(wsSettings.Account)
	if err != nil {
		logger.Error().Err(err).Msg("Database error retrieving account")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	// Only the account owner or a hub_admin may create a workspace in an account.
	// A missing account gets the same response, so callers cannot probe for account IDs.
	if !accountFound || (accountOwner != claims.Username && !HasRole(claims.RealmAccess.Roles, "hub_admin")) {
		reason := "user does not own the account"
		if !accountFound {
			reason = "account not found"
		}
		logger.Warn().Str("account_id", wsSettings.Account.String()).Str("requested_by", claims.Username).Msg("Unable to create a workspace - " + reason)
		WriteResponse(w, http.StatusForbidden, "Unable to create a workspace - you are not the owner of this account")
		return
	}

	// The account must be approved before it can hold workspaces
	if accountStatus != AccountStatusApproved {
		logger.Warn().Str("account_id", wsSettings.Account.String()).Msg("Unable to create a workspace - account has not been approved")
		WriteResponse(w, http.StatusForbidden, "Unable to create a workspace - account has not been approved")
		return
	}

	// Check the name is DNS-compatible
	if !IsDNSCompatible(wsSettings.Name) {
		logger.Warn().Str("workspace_name", wsSettings.Name).Msg("Invalid workspace name. Not DNS compatible")
		WriteResponse(w, http.StatusBadRequest, "invalid workspace name: must contain only a-z and -, not start with - and be less than 63 characters")
		return
	}

	// Check that the workspace name does not already exist
	workspaceExists, err := svc.DB.CheckWorkspaceExists(wsSettings.Name)
	if err != nil {
		logger.Error().Err(err).Msg("Database error checking workspace existence")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	// Return a conflict response if the workspace name already exists
	if workspaceExists {
		logger.Warn().Str("workspace_name", wsSettings.Name).Msg("Workspace name already exists")
		WriteResponse(w, http.StatusConflict, "workspace with name %s already exists", wsSettings.Name)
		return
	}

	// Create a group in Keycloak - the group name is the same as the workspace name
	wsSettings.Owner = claims.Username
	statusCode, err := svc.KC.CreateGroup(wsSettings.Name)

	if err != nil {
		logger.Error().Err(err).Str("name", wsSettings.Name).Msg("Failed to create Keycloak group")
		WriteResponse(w, statusCode, nil)
		return
	}

	logger.Info().Str("name", wsSettings.Name).Msg("Group created successfully")

	// Find the group ID just created from keycloak
	group, err := svc.KC.GetGroup(wsSettings.Name)

	if err != nil {
		logger.Error().Err(err).Str("name", wsSettings.Name).Msg("Failed to retrieve Keycloak group")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	accountOwnerID := claims.Subject
	err = svc.KC.AddMemberToGroup(accountOwnerID, group.ID)
	if err != nil {
		logger.Error().Err(err).Str("user_id", claims.Subject).Str("group_id", group.ID).Msg("Failed to add user to group")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	logger.Info().Str("user_id", claims.Subject).Str("group_id", group.ID).Msg("User added to Keycloak group successfully")

	// Begin the workspace creation transaction
	wsSettings.Status = "creating"

	// New workspaces have no category and pay the default rate. Only a hub admin can set one,
	// via the category endpoint, so ignore any category in the request.
	wsSettings.Category = nil

	// Define default object and block stores
	wsSettings.Stores = &[]ws_manager.Stores{
		{
			Object: []ws_manager.ObjectStore{
				{Name: wsSettings.Name},
			},
			Block: []ws_manager.BlockStore{
				{Name: wsSettings.Name},
			},
		},
	}
	tx, err := svc.DB.CreateWorkspace(&wsSettings)
	if err != nil {
		logger.Error().Err(err).Msg("Database error creating workspace")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	// Publish a message for workspace creation
	err = svc.Publisher.Publish(wsSettings)
	if err != nil {
		logger.Error().Err(err).Msg("Failed to publish workspace creation event")
		tx.Rollback()
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	// Commit the transaction after successful publishing
	if err := svc.DB.CommitTransaction(tx); err != nil {
		logger.Error().Err(err).Msg("Failed to commit transaction")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	logger.Info().Str("workspace_name", wsSettings.Name).Msg("Workspace created successfully")

	// Send response
	var location = fmt.Sprintf("%s/%s", r.URL.Path, wsSettings.ID)
	WriteResponse(w, http.StatusCreated, wsSettings, location)

}

// Deletes a workspace and its associated resources.
func (svc *WorkspaceService) DeleteWorkspaceService(w http.ResponseWriter, r *http.Request) {

	logger := zerolog.Ctx(r.Context())

	// Extract the claims to get the users KC ID
	claims, ok := r.Context().Value(middleware.ClaimsKey).(authn.Claims)
	if !ok {
		logger.Warn().Msg("Unauthorized request: missing claims")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Workspace Scoped tokens not authorized to delete workspace
	if claims.Workspace != "" {
		logger.Warn().Msg("Unauthorized request: workspace scoped token")
		WriteResponse(w, http.StatusUnauthorized, nil)
		return
	}

	// Parse the workspace ID from the URL path
	workspaceID := mux.Vars(r)["workspace-id"]

	// Only the account owner, a workspace admin or a hub_admin may delete a workspace
	authorized, err := isUserWorkspaceAuthorized(svc.DB, svc.KC, claims, workspaceID, true)
	if err != nil {
		logger.Error().Err(err).Str("workspace_id", workspaceID).Msg("Failed to authorize workspace")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}
	if !authorized {
		logger.Warn().Str("workspace_id", workspaceID).Msg("Access denied: workspace deletion")
		WriteResponse(w, http.StatusForbidden, "Access Denied: Must be the account owner or a workspace admin")
		return
	}

	var wsSettings ws_manager.WorkspaceSettings
	wsSettings.Name = workspaceID
	wsSettings.Status = "deleting"

	// Publish a message for workspace deletion
	err = svc.Publisher.Publish(wsSettings)
	if err != nil {
		logger.Error().Err(err).Msg("Failed to publish workspace deletion event")
		WriteResponse(w, http.StatusInternalServerError, nil)
		return
	}

	WriteResponse(w, http.StatusNoContent, nil)

}
