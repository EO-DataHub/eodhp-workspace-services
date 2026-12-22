# Workspace Services

## Unreleased

- Added `consume-credit-status` command, which emails workspace owners when a workspace goes below zero or past its credit allowance
- Added `creditStatus` config section
- `consume-credit-status` retries a failed message at 1, 2, 4 and 8 minutes, then every 15 minutes; the last of 10 deliveries comes about 90 minutes after the first failure, and a message that still fails reaches the dead-letter topic about 15 minutes after that. It also sends nothing for a transition older than one already handled for the workspace. The dead-letter topic gets a `<subscription>-dlq` subscription so its messages are kept
- Keycloak requests time out after 30 seconds instead of waiting forever
- Moved the SES email helper into the `emails` package so account emails and credit status emails share it

## v0.7.6 (31-03-2025)

- Added data-loader endpoint to store STAC items to /eodh-config workspace S3 prefix

## v0.7.5 (26-03-2025)

- Added account approval
- More robust unit tests

## v0.7.4 (25-03-2025)

- Fixed typo in openapi session endpoint url

## v0.7.3 (19-03-2025)

- Added access control for workspace scoped tokens
- Added `DELETE` endpoint for workspaces

## v0.7.2 (19-03-2025)

- Added temporary workspace scoped session endpoint

## v0.7.0 (20-02-2025)

- Added `POST /workspaces/<workspace>/linked-accounts

## v0.6.9 (20-02-2025)

- Getting group membership from keycloak API instead of claims
- Added OpenAPI doc generation and endpoint to view them (s3 only)
- Get S3 credentials from user scoped token

## v0.6.6 (14-02-2025)

- Added more logging
- Added new columns to billing accounts

## v0.6.5 (12-02-2025)

- Revert to using workspace name as object/block store names

## v0.6.4 (06-02-2025)

- Using `username` instead of `user-id` to add/remove users to/from a workspace

## v0.6.3 (04-02-2025)

- App is more RESTful
- Removed implementation details in API response not needed (e.g. `fsID`)
- Added `host`, `bucket`, `prefix` to the object store API response
- Added `mount_point` to the block store API response

## v0.6.1 (27-01-2025)

- Account owner of a workspace autoamtically added to the KC group
- Created system defined default object/block stores upon workspace creation

## v0.6.0 (14-01-2025)

- Added Workspace management endpoints
- More RESTful system architecture

