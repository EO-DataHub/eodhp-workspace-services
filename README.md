# EO DataHub Workspace Services
An API gateway to the EO DataHub to manage workspace related API requests and process events for workspace management.

## Getting Started
### Requisites
- Go 1.24 or higher
- Access to a PostgresSQL database
- Apache Pulsar installed locally or access to a Pulsar cluster

### Installation
Clone the repository:
```
git clone git@github.com:EO-DataHub/eodhp-workspace-services.git
cd eodhp-workspace-services
```

## Usage

### Configuration File

The config is in the proposed format:
```
host: {{ENV}}.eodatahub.org.uk
basePath: /api
docsPath: /api/docs/workspace-services
accounts:
  serviceAccountEmail: platform@account-verification.{{ENV}}.eodatahub.org.uk
  helpdeskEmail: enquiries@eodatahub.org.uk
database:
  driver: pgx
  source: postgres://{{.SQL_USER}}:{{.SQL_PASSWORD}}@{{.SQL_HOST}}:{{.SQL_PORT}}/{{.SQL_DATABASE}}?search_path={{.SQL_SCHEMA}}
pulsar:
  url: pulsar://<<REPLACE>>
  topicProducer: persistent://public/default/workspace-settings
  topicConsumer: persistent://public/default/workspace-status
  subscription: workspace-status-sub
keycloak:
  url: "https://{{ENV}}.eodatahub.org.uk/keycloak"
  realm: eodhp
  clientId: eodh-workspaces
aws:
  account: {{AWS_ACCOUNT_ID}}
  cluster_prefix: eodhp-{{ENV}}
  region: eu-west-2
  workspace_domain: workspaces.{{ENV}}.eodhp.eco-ke-staging.com
  s3:
    bucket: workspaces-eodhp-{{ENV}}
    host: s3-accesspoint.eu-west-2.amazonaws.com
    roleArn: arn:aws:iam::{{AWS_ACCOUNT_ID}}:role/WorkspaceServices-{{AWS_CLUSTER_NAME}}
files:
  responseTimeFormat: "2006-01-02T15:04:05Z"
  maxUploadFormMemoryMB: 32
  blockBaseUrl: "http://efs-nginx:80"
  blockTimeoutSeconds: 30
providers:
  airbus:
    access_token_url: https://authenticate.foundation.api.oneatlas.airbus.com/auth/realms/IDP/protocol/openid-connect/token
    optical_contracts_url: https://order.api.oneatlas.airbus.com/api/v1/contracts
    sar_contracts_url: https://sar.api.oneatlas.airbus.com/v1/user/whoami
creditStatus:
  topic: persistent://public/default/workspace-credit-status-transitions
  subscription: workspace-services-credit-status
  creditsUrl: https://{{ENV}}.eodatahub.org.uk/#/accounting/credits
  sendEmails: false
```
The config map is defined in `eodhp-argocd-deployment` `app/workspace-services/base/config.yaml`

Files configuration:
- `files.maxUploadFormMemoryMB`: Maximum multipart form memory (in MB) used when parsing upload requests.
- `files.responseTimeFormat`: Go time layout used to format file timestamps in API responses.
- `files.blockBaseUrl`: Base URL of the block-store nginx endpoint used for block file operations.
- `files.blockTimeoutSeconds`: HTTP timeout (in seconds) for block-store requests.

Credit status configuration (used only by `consume-credit-status`):
- `creditStatus.topic`: Pulsar topic of workspace credit status transitions, `persistent://public/default/workspace-credit-status-transitions`. Required.
- `creditStatus.subscription`: Pulsar subscription name. Defaults to `workspace-services-credit-status`.
- `creditStatus.creditsUrl`: link to the Credits page that the emails give. Required when `sendEmails` is on.
- `creditStatus.sendEmails`: send the emails through SES. Defaults to `false`, in which case each email is only logged and the transition is still recorded as handled, so it is never emailed later.

The credit status emails are sent from `accounts.serviceAccountEmail` and tell the reader to contact `accounts.helpdeskEmail` to top up. With `sendEmails` on, the command refuses to start if `accounts.serviceAccountEmail`, `creditStatus.creditsUrl` or `accounts.helpdeskEmail` is empty.


## CLI Options
The service has four primary CLI functions:
- API Server (`serve`)
- Workspace Status Updater (`consume`)
- Credit Status Notifier (`consume-credit-status`)
- Database Reconciler (`reconcile`)

### API Server
This hosts the API endpoints for billing accounts and workspaces. The API documentation can be viewed at https://staging.eodatahub.org.uk/api/docs/workspace-services/index.html

Run this with:

`go run main.go serve --config {path-to-config.yaml}`


### Workspace Status Updater
This listens for workspace status updates from pulsar topic `persistent://public/default/workspace-status`. It will update the database accordingly.

Run this with:

`go run main.go consume --config {path-to-config.yaml}`


### Credit Status Notifier
This listens for workspace credit status transitions from pulsar topic `persistent://public/default/workspace-credit-status-transitions` (set by `creditStatus.topic`), published by accounting-service. It uses a `Key_Shared` subscription so each workspace's transitions are handled in order until a message is retried. A failed message is retried at 1, 2, 4 and 8 minutes, then every 15 minutes. The last of 10 deliveries comes about 90 minutes after the first failure, and a message that still fails reaches `<topic>-dlq` about 15 minutes after that. A failure on the last delivery is logged at error level. The dead letter topic is created with a subscription, `<subscription>-dlq`, so Pulsar keeps its messages until they are read.

The workspace owner is emailed when the workspace goes below zero (`in_credit` to `in_allowance`) or past its allowance (any status to `overdrawn`). Other transitions send nothing. Each transition `uuid` is recorded in the `credit_status_transitions` table once handled, with the owner's username (not their email address), so a redelivered message is never emailed twice. A transition older than one already handled for the same workspace (for example, a retried message that arrives after a later change) is recorded and sends nothing. The email wording is in `emails/below-zero.txt` and `emails/past-allowance.txt`; the command refuses to start if a template does not parse. Use `--log debug` to log the full body of each email.

Run this with:

`go run main.go consume-credit-status --config {path-to-config.yaml}`


### Database Reconciler
This reconciles workspaces that exist in the database against what exists in the cluster, making sure that the database serves as the source of truth against these resources

Run this with:

`go run main.go reconcile --config {path-to-config.yaml}`

## Local Setup

### Docker Development Environment
This repository includes a local Docker Compose setup that runs:
- K3s (local Kubernetes cluster)
- Postgres
- Pulsar (standalone)
- MinIO (S3-compatible)
- Keycloak (dev realm)
- Workspace Services API

Start the environment:
```
docker compose up --build
```

Key files:
- `docker-compose.yml`
- `config/local-docker.yaml`
- `config/keycloak/realm-eodhp.json`
- `config/db/seed.sql`

Default local endpoints:
- API: http://localhost:8080
- Keycloak: http://localhost:8081
- MinIO Console: http://localhost:9001 (user: `minio`, pass: `minio123`)

Expected container state:
- Running: `eodhp-workspace-services`, `eodhp-k3s`, `eodhp-postgres`, `eodhp-pulsar`, `eodhp-minio`, `eodhp-keycloak`
- Exited (one-off jobs): `workspace-migrate-1`, `db-seed-1`, `k3s-init-1`, `minio-init-1`, `pulsar-init-1`

Keycloak dev user:
- username: `dev-user`
- password: `devpass`
- client: `eodh-workspaces`
- client secret: `eodh-workspaces-secret`

Obtain a token:
```
curl -X POST http://localhost:8081/realms/eodhp/protocol/openid-connect/token \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "grant_type=password&client_id=eodh-workspaces&client_secret=eodh-workspaces-secret&username=dev-user&password=devpass"
```

MinIO bucket (created automatically): `workspaces-eodhp-local`

### Local Kubernetes secrets

The Compose environment starts a local K3s cluster and mounts its internal kubeconfig into Workspace Services. This enables the linked-account and Open Cosmos session routes without requiring a developer's host kubeconfig.

The `k3s-init` service creates namespaces for the workspaces in `config/db/seed.sql`:

```text
ws-eodh-demos
ws-samples-airbus-optical
ws-samples-airbus-sar
ws-samples-planet
```

List the secrets for a local workspace:

```bash
docker compose exec k3s kubectl -n ws-eodh-demos get secrets
```

Inspect an Open Cosmos user secret:

```bash
docker compose exec k3s kubectl -n ws-eodh-demos get secret oauth-open-cosmos-<user-sub> -o yaml
```

The values under `data` are Base64 encoded by Kubernetes. Decode an individual value with:

```bash
docker compose exec k3s kubectl -n ws-eodh-demos get secret oauth-open-cosmos-<user-sub> -o jsonpath='{.data.user_sub}' | base64 -d
```

### Database
To connect to the database, setup an SSH tunnel:

`ssh -i <PATH-TO-PRIVATE-KEY> -L 8443:<REMOTE-HOST>:5432 <SSH-USER>@<SSH-HOST> -N`

A database proxy EC2 instance is used to connect.


### Pulsar
Make sure pulsar is installed. If you run `./pulsar standalone` and amend the config file to your localhost, then the app will attach to it.



## Deployment

```make VERSION={VERSION} dockerpush```


## Docs
This project uses `swaggo/swag` to generate API documentation from inline comments in Go code.

Use the following Makefile target to generate and convert the documentation:

```make docs```

This produces:
- `./docs/swagger.json`: API spec in Swagger 2.0 (OpenAPI v2)
- `./docs/swagger.yaml`: YAML version of the same
- `./docs/openapi.yaml`: OpenAPI v3-compliant version (converted)
 
The `swaggo/swag` tool only supports Swagger 2.0 (OpenAPI v2) and does not generate OpenAPI v3 specs natively. If your tooling or downstream consumers require OpenAPI v3, you must use a converter like `swagger2openapi` to upgrade the spec.

This is handled automatically in the make docs step, but keep in mind that certain OpenAPI v3 features will only be available after conversion.


`swagger2openapi` must be installed on your system. You can install it via:

```npm install -g swagger2openapi```
