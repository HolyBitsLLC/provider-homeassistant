# provider-homeassistant

A native [Crossplane](https://www.crossplane.io/) provider for declarative Home Assistant configuration. It is **not** an Upjet/Terraform provider: it is a small controller built directly on `crossplane-runtime/v2`, `controller-runtime`, and the Home Assistant REST and WebSocket APIs.

- API group: `homeassistant.holybitsllc.io`
- Version: `v1alpha1`
- License: Apache-2.0
- Package image: `ghcr.io/holybitsllc/provider-homeassistant`

## Overview

Phase 1 manages seven Home Assistant configuration areas plus an optional area registry resource:

| Kind | Scope | External name | What it manages |
| --- | --- | --- | --- |
| `Integration` | Namespaced | Home Assistant config `entry_id` (set after create, or supplied via annotation for adoption) | A config entry created through its config flow; title and disabled state; deletion. |
| `IntegrationOptions` | Namespaced | Config `entry_id` | Options of an existing config entry through its options flow. Delete is a no-op. |
| `AssistPipeline` | Namespaced | Pipeline ULID `id` | Full CRUD of an Assist pipeline via `assist_pipeline/pipeline/*`. |
| `PreferredAssistPipeline` | Namespaced | fixed `preferred` | Selects the singleton preferred Assist pipeline. Delete forgets only. |
| `EntityExposure` | Namespaced | `entityId` | Assist exposure flags for the listed assistants only. |
| `User` | Namespaced | Home Assistant `user_id` | A user, its system group, active/local-only flags, and an optional password login. |
| `Area` | Namespaced | Area registry `area_id` | Full CRUD of an area registry entry. |
| `ProviderConfig` | Namespaced | n/a | Credentials for managed resources in the same namespace. |
| `ClusterProviderConfig` | Cluster | n/a | Credentials usable from every namespace. |
| `ProviderConfigUsage` / `ClusterProviderConfigUsage` | Namespaced / Cluster | n/a | Crossplane usage tracking objects. |

Every managed resource is a standard Crossplane v2 managed resource with a namespaced spec, `Ready` and `Synced` conditions, `managementPolicies` (including deletion policy behavior), and a `providerConfigRef` that accepts either a namespaced `ProviderConfig` or a cluster-scoped `ClusterProviderConfig`. Usage is tracked as a namespaced `ProviderConfigUsage` in the managed resource's namespace for both reference kinds.

All managed resources can be placed in any namespace; the examples use `crossplane-system`. The CRDs are installed by the Crossplane package; `SafeStart` is enabled in `package/crossplane.yaml`, so controllers wait until their CRDs are established.

## Architecture

```
Crossplane managed reconciler (per CR)
        │
        ▼
connector ──► ProviderConfig / ClusterProviderConfig ──► Secret or file (JSON)
        │                 │
        │                 └─► ProviderConfigUsage tracked before use
        ▼
internal/ha Client
  ├─ REST  https://<host>/api/...            Authorization: Bearer <token>
  └─ WebSocket ws(s)://<host>/api/websocket  auth_required → auth → auth_ok
                                              one connection per command, id=1
        │
        ▼
Home Assistant REST views + WebSocket commands
```

- `internal/ha` contains the shared client: credential parsing, REST helper with HA error extraction, WebSocket handshake/command correlation, config-flow and options-flow drivers, and the exact API interactions used by the controllers.
- WebSocket commands open a dedicated connection, perform `auth_required` → `auth` → `auth_ok`, send one command with an incrementing id, ignore unrelated events, and close the connection. A connect-per-operation design avoids shared-socket concurrency bugs for Phase 1.
- Config flows are driven over REST: `POST /api/config/config_entries/flow` with `{"handler": domain}`, then `POST`/`GET /api/config/config_entries/flow/{flow_id}` for `form`, `menu`, `progress`, and `create_entry` results. Failed flows are aborted with `DELETE` on the flow resource.
- Options flows: `POST /api/config/config_entries/options/flow` with `{"handler": entry_id}` starts the flow. Observe reads the first form's current suggested/default values and aborts the flow before anything is saved. Update walks all forms, overlaying only the fields provided in the spec.
- Controllers use `crossplane-runtime`'s managed reconciler and register behind the SafeStart gate. Each controller package exposes an interface for the HA client methods it needs; tests use fakes, `httptest` REST servers, an in-process WebSocket test server, and controller-runtime's fake Kubernetes client.

### Package layout

The installable artifact is a Crossplane package image. `hack/assemble-package-stream.sh` concatenates `package/crossplane.yaml` and every CRD in `package/crds/*.yaml` into a single multi-document `/package.yaml` stream, which is what Crossplane reads from a package image. The Dockerfile builds the provider binary and that stream; CI validates the stream on every pull request and push.

```bash
# Build the package image locally
docker build -f cluster/images/provider-homeassistant/Dockerfile -t provider-homeassistant:dev .
```

## Installation

The workflow publishes the package to GitHub Container Registry:

- push to `main`: `ghcr.io/holybitsllc/provider-homeassistant:main` and `:sha-<full sha>`
- push tag `v*`: `ghcr.io/holybitsllc/provider-homeassistant:vX.Y.Z` and `:sha-<full sha>`
- manual `workflow_dispatch`: `ghcr.io/holybitsllc/provider-homeassistant:sha-<full sha>`

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-homeassistant
spec:
  package: ghcr.io/holybitsllc/provider-homeassistant:v0.1.0
```

Use an immutable version tag (or digest) in production. The GHCR package must be publicly readable if the cluster pulls it without an image pull secret. The package ships its CRDs, so no separate CRD apply is required.

Then create credentials and a `ProviderConfig` (or `ClusterProviderConfig`); see `examples/provider/`.

## Credentials

Provider credentials are a JSON object supplied through `credentials.source: Secret` or `credentials.source: Filesystem`:

```json
{
  "url": "https://ha.example.com",
  "token": "LONG_LIVED_ACCESS_TOKEN",
  "insecure": false,
  "timeout": "30s"
}
```

| Key | Required | Description |
| --- | --- | --- |
| `url` | yes | Base URL of Home Assistant (`http` or `https`), e.g. `https://ha.dittmanfamily.com` or an in-cluster service URL. REST calls use `<url>/api/...`; WebSocket uses `ws(s)://<host>/api/websocket`. |
| `token` | yes | A long-lived access token of an **admin or owner** user. Never commit or log it. |
| `insecure` | no | Skip TLS certificate verification (default `false`). |
| `timeout` | no | Go duration string bounding REST and WebSocket operations (default `30s`, must be positive). |

```yaml
apiVersion: homeassistant.holybitsllc.io/v1alpha1
kind: ProviderConfig
metadata:
  name: default
  namespace: crossplane-system
spec:
  credentials:
    source: Secret
    secretRef:
      name: homeassistant-credentials
      namespace: crossplane-system
      key: credentials
---
apiVersion: homeassistant.holybitsllc.io/v1alpha1
kind: ClusterProviderConfig
metadata:
  name: default
spec:
  credentials:
    source: Secret
    secretRef:
      name: homeassistant-credentials
      namespace: crossplane-system   # required for ClusterProviderConfig
      key: credentials
```

- For `providerConfigRef.kind: ProviderConfig`, the `ProviderConfig` is read from the managed resource's namespace. `ProviderConfigRef` uses `kind: ClusterProviderConfig` when `kind` is omitted or empty.
- For `credentials.source: Filesystem`, set `credentials.fs.path` to a JSON file path in the provider pod (for example a mounted Secret volume).
- The credential JSON is parsed per reconcile; the token is only placed in the `Authorization` header / WebSocket auth message and is never written to status, events, or logs.

## Managed resources

### `Integration`

Creates and manages a Home Assistant config entry via its config flow.

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `domain` (required) | Integration domain / config flow handler, e.g. `shelly`, `esphome`. Immutable; a mismatch with an adopted entry's domain is an error. |
| `steps` | Map of `step_id` → object of form fields. Use `{}` for an empty form. A menu step is answered with `{"next_step_id": "<option>"}`. Required when creating unless the flow completes without a form. |
| `sensitiveStepsSecretRef` | Optional Secret key selector (same namespace as the MR by default, or `namespace`). The key holds a JSON object with the same `step_id` → fields shape; it is merged over `steps` (sensitive fields win). |
| `disabled` | Optional bool. When set, drives `disabled_by`: `true` disables as `"user"`, `false` enables. Omitted means observed but not managed. |
| `titleOverride` | Optional string applied via `config_entries/update`. Omitted means observed but not managed. |

Behavior:

- **Observe** lists `GET /api/config/config_entries/entry?domain=<domain>` and matches `external-name` to `entry_id`. Status reports `entryId`, `domain`, `title`, `state`, `source`, `disabledBy`, `reason`, `errorReason`, and `stepsHash`.
- **Create** runs the config flow and stores the resulting `entry_id` in `crossplane.io/external-name`.
- **Update** changes the title and/or disabled state over WebSocket (`config_entries/update`, `config_entries/disable`). **Home Assistant cannot update config entry inputs in place.** Changing `spec.forProvider.steps` after creation produces an error requiring delete and recreate; the controller never silently destroys an entry.
- **Adoption** requires only the `crossplane.io/external-name: <entry_id>` annotation (plus `domain`). `steps` is optional on adoption; the first observation records `stepsHash` as the baseline.
- **Delete** calls `DELETE /api/config/config_entries/entry/{entry_id}`. A missing entry is treated as already deleted.

`sensitiveStepsSecretRef` values are only used for the config flow request during Create; they are never stored in status, events, or error messages. `stepsHash` is a SHA-256 digest of the public `spec.forProvider.steps` only.

### `IntegrationOptions`

Manages an existing config entry's options flow.

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `entryId` | Config `entry_id` to manage. Mutually exclusive with `entryRef`. |
| `entryRef.name` | Reference to an `Integration` in the same namespace; its `external-name` (or `status.atProvider.entryId`) is used. Mutually exclusive with `entryId`. |
| `steps` | Optional map of `step_id` → fields. Only provided fields are managed; set a field to `null` to unset an optional option. |
| `sensitiveStepsSecretRef` | Optional Secret key selector merged over `steps` at reconcile time. |

Behavior:

- `external-name` is the config entry ID. A fresh resource goes through Create, which sets `external-name`, verifies the entry exists and supports options, and applies steps (or validates the first form if no steps are provided).
- **Observe** starts the options flow, reads the first form and its current values (`description.suggested_value`, else `default`), and aborts (`DELETE`) the flow before anything is saved. Only fields provided for the first form's `step_id` are compared, and absent values are treated as unset. There is no delete no-op side effect: **Delete leaves options unchanged in Home Assistant.**
- **Update** starts the options flow and answers every form with its current suggested values overlaid with the provided fields for that `step_id`. All provided step IDs must be shown, and loops are rejected.
- `status.atProvider.stepsHash` digests the desired `spec.steps` plus the referenced Secret's identity and `resourceVersion` (never its contents). This detects spec changes and Secret rotations for steps that cannot be observed from the first form; after an update the digest is recorded so the resource does not hot-loop.
- **Limitation:** options flows that start with (or contain) a menu are not supported and return a clear `ErrOptionsMenuUnsupported` error. Drift detection is only possible for the first form; later forms are reapplied when the desired digest changes.

### `AssistPipeline`

Full CRUD over `assist_pipeline/pipeline/*`.

`spec.forProvider` fields: `name`, `language`, `conversationEngine`, `conversationLanguage`, optional `sttEngine`, `sttLanguage`, `ttsEngine`, `ttsLanguage`, `ttsVoice`, `wakeWordEntity`, `wakeWordId`, and `preferLocalIntents` (default `false`). CRD validation requires `sttEngine` and `sttLanguage` together and `ttsEngine` and `ttsLanguage` together.

- **Create** sends all fields (nulls for unset optional fields) and stores the returned ULID in `external-name`.
- **Observe** uses `assist_pipeline/pipeline/list` to find the pipeline and computes `status.atProvider.preferred` by comparing `preferred_pipeline`. Status echoes the non-secret observed fields.
- **Update** sends the full field set to `assist_pipeline/pipeline/update`.
- **Delete** calls `assist_pipeline/pipeline/delete`; a missing pipeline is success. Home Assistant refuses to delete the preferred pipeline (`not_allowed`), which surfaces as a clear error wrapping `ha.ErrPreferredPipeline`; make another pipeline preferred first.

### `PreferredAssistPipeline`

Selects the singleton preferred Assist pipeline. `spec.forProvider.pipelineId` is required. `external-name` is fixed to `preferred`.

- **Observe** compares the preferred ID returned by `assist_pipeline/pipeline/list` with `pipelineId`; status reports the observed preferred `pipelineId` and `name`.
- **Create/Update** call `assist_pipeline/pipeline/set_preferred {pipeline_id}`.
- **Delete is a no-op**: it forgets the resource and leaves Home Assistant's preferred pipeline unchanged.

### `EntityExposure`

Manages exposure flags for one entity and only the assistants listed in the spec.

`spec.forProvider`: `entityId` (required; also used as `external-name`), `assistants` (non-empty list of `conversation`, `cloud.google_assistant`, `cloud.alexa`), and `expose` (bool).

- **Observe** calls `homeassistant/expose_entity/list`. Home Assistant only reports truthy entries, so an absent entity/assistant means `false`. Partial exposures are handled: for example, with `expose: true` and assistants `[conversation, cloud.alexa]`, only `conversation` being present is drift and Update re-exposes both listed assistants. Assistants outside `spec.assistants` are ignored and never modified.
- **Create** calls `homeassistant/expose_entity {assistants, entity_ids: [entityId], should_expose}` and sets `external-name` to `entityId`. Adoption is by setting `crossplane.io/external-name` to the entity ID.
- **Update** calls `homeassistant/expose_entity` with all listed assistants and the desired bool.
- **Delete** is best effort: if this resource exposed any listed assistant (or `expose` is true), it calls `homeassistant/expose_entity` with `should_expose: false` for the listed assistants and ignores errors so deletion is not blocked; assistants outside the spec are never touched.

### `User`

Manages a Home Assistant user via `config/auth/*` and an optional username/password login via `config/auth_provider/homeassistant/*`.

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `name` (required) | Display name. |
| `username` | Optional Home Assistant password-login username. A literal password is not accepted. |
| `passwordSecretRef` | Optional Secret key selector holding the password. Required when creating a username login or when a credential must be set. `username` is required whenever `passwordSecretRef` is set. |
| `group` | `admin`, `user` (default), or `read-only`, mapped to `system-admin`, `system-users`, `system-read-only`. |
| `localOnly` | Optional bool (default `false`). |
| `isActive` | Optional bool (default `true`). |

Behavior:

- **Create** calls `config/auth/create {name, group_ids, local_only}` and handles the HA response shapes `{"user": {...}}`, `{"user_entry": {...}}`, a top-level user, or a bare user ID string. The returned ID becomes `external-name`. If `username` is set, the password Secret is read and validated *before* creating the HA user, then `config/auth_provider/homeassistant/create {user_id, username, password}` creates the login.
- **Observe** calls `config/auth/list`, finds the user by `external-name`, and compares `name`, exact single group ID, `local_only`, `is_active`, and `username` (when specified). Status reports `userId`, `username`, `group`, `isAdmin`, `isOwner`, `isActive`, `localOnly`, `hasCredentials` (any credential in `credentials[]`), `hasPasswordLogin`, and `passwordSecretResourceVersion`. The password is never stored, logged, or hashed into status.
- **Password rotation:** the controller records only the referenced Secret's `resourceVersion`. On adoption/first observation the current credential is accepted and that version is recorded as a baseline. If the Secret is later updated (resourceVersion changes), Update calls `config/auth_provider/homeassistant/admin_change_password`. Changing an existing login's username calls `config/auth_provider/homeassistant/admin_change_username` (and sets the supplied password).
- **Update** calls `config/auth/update {user_id, name, is_active, group_ids, local_only}` and creates or updates credentials as needed.
- **Delete** calls `config/auth/delete {user_id}`. Home Assistant refuses to delete the owner, system-generated users, or the token's own user; those errors are surfaced clearly.
- **HA permission limits:** modifying an existing user's username/password with `admin_change_username` / `admin_change_password` requires the **owner's** token. A non-owner admin token can create users (including non-admin `hermes` in `system-users`) and update their profile fields, but owner/system users cannot be deleted, owner-only credential changes fail with HA's error, and HA also refuses to delete the token's own user.
- Long-lived access tokens for users are **not** managed in Phase 1.

### `Area`

Full CRUD of the Home Assistant area registry via `config/area_registry/*`. `spec.forProvider`: `name` (required), optional `aliases`, `floorId`, `icon`, `labels`, `picture`, `temperatureEntityId`, `humidityEntityId`. `external-name` is the HA-generated `area_id`. Observe compares aliases/labels as sets and nullable fields by value. Create omits null-only `floor_id`/`icon` (HA's create schema rejects null there); Update sends explicit nulls to clear nullable settings. Delete tolerates an already-missing area.

## Security

- Use a long-lived access token from a dedicated **admin or owner** Home Assistant user. Home Assistant has no fine-grained scoped token for these APIs; treat the token as highly privileged.
- Store credentials, sensitive config-flow steps, options secrets, and user passwords in Kubernetes Secrets referenced by name/key only. The provider reads them at reconcile time and never writes their values to status, events, logs, or error strings.
- Flow error messages include only step IDs, field names, and HA error codes — never submitted field values. Menu choices and malformed sensitive JSON are not echoed.
- Status never contains secret values. `Integration.status.atProvider.stepsHash` hashes only public spec steps. `IntegrationOptions.status.atProvider.stepsHash` hashes public spec steps plus the referenced Secret's name/key/resourceVersion, never contents. `User.status.atProvider.passwordSecretResourceVersion` records only Secret metadata.
- `kubectl get` of the referenced Secrets is still governed by Kubernetes RBAC; restrict access to the provider namespace and the Secrets it reads.
- `insecure: true` disables TLS verification and should only be used for trusted in-cluster endpoints. Prefer `https` with a valid certificate.

## Home Assistant API limitations

- **Config entry inputs are write-only.** Home Assistant does not expose the data submitted to a config flow and cannot update it in place. `Integration` therefore treats `steps` / `sensitiveStepsSecretRef` as create-time inputs. A change to `spec.forProvider.steps` sets an error requiring delete and recreate; the provider never implicitly deletes data.
- **Config entries** cannot be renamed by domain; `domain` is immutable.
- **Options flows** starting with a menu are unsupported. Drift detection only covers the first form's provided fields; changes to later forms and Secret rotations are detected via the desired digest and applied on Update. Observe aborts the options flow before saving.
- **Assist pipelines:** the preferred pipeline cannot be deleted in Home Assistant. `PreferredAssistPipeline` deletion forgets the resource and leaves HA unchanged.
- **Users:** passwords are write-only in HA, so password drift outside Kubernetes cannot be observed; rotation is triggered by changing the referenced Secret's `resourceVersion`. Owner-only operations (`admin_change_username`, `admin_change_password`) fail with a clear error if the provider token is not the owner. Deleting the owner, system-generated users, or the token's own user is rejected by HA. Long-lived token creation/revocation is not implemented (HA only allows self-service token creation; a provider cannot mint tokens for other users).
- **Out of scope in Phase 1:** YAML-only settings (`configuration.yaml`), HomeKit, Google Assistant / Alexa cloud setup, dashboards/Lovelace, automations/helpers, floors/labels/devices, and any resource not listed above. Only the exact REST/WebSocket interactions documented here are implemented.
- Adoption relies on `crossplane.io/external-name`; if an adopted external object is deleted in HA, Crossplane will attempt to create a replacement (for `Integration`, missing steps then fail clearly).

## Examples

See `examples/` for manifests using placeholders and Secret references only:

- `examples/provider/credentials-secret.example.yaml` (placeholder Secret JSON), `providerconfig.yaml`, `clusterproviderconfig.yaml`, `providerconfig-filesystem.yaml`
- `examples/integration.yaml` (create and adopt), `examples/integration-options.yaml`
- `examples/assist-pipeline.yaml`, `examples/preferred-assist-pipeline.yaml`
- `examples/entity-exposure.yaml`, `examples/user.yaml`, `examples/area.yaml`

No real tokens or passwords are present in this repository.

## Development and testing

Requirements: Go 1.25+ (local development used Go 1.26.1), Docker (optional, for building the package image), Python 3 with PyYAML (optional, for local CRD validation), and `actionlint` (optional, for workflow linting).

```bash
go generate ./apis/...        # deepcopy, managed methods, and CRD YAMLs
go test ./...                 # unit tests (httptest REST, WebSocket test server, fake k8s client)
go vet ./...
gofmt -l apis cmd internal    # must print nothing
CGO_ENABLED=0 go build ./...
sh hack/assemble-package-stream.sh package /tmp/package.yaml
actionlint .github/workflows/*.yml
```

Test coverage highlights:

- WebSocket auth handshake (`auth_required`/`auth`/`auth_ok`/`auth_invalid`), command result correlation, event skipping, error results, and timeouts.
- ProviderConfig resolution for `Secret` and `Filesystem`, namespaced and cluster configs, usage tracking against the controller-runtime fake client.
- Config-flow walking (form, menu list/object, progress polling, create_entry, abort, missing step, invalid menu choice) and options-flow read/abort + overlay/submit against `httptest` servers, including assertions that secret values never appear in errors or status.
- Per-resource Create/Observe/Update/Delete, adoption/external-name, drift, and error paths with fake HA clients.
- Sensitive step merging and no-leak checks for `Integration` and `IntegrationOptions`; partial-assistant logic and best-effort cleanup for `EntityExposure`; preferred pipeline delete no-op; `User` group mapping/password secrets/credential rotation and owner-only paths.

CI (`.github/workflows/harbor-publish.yml`) is fully self-contained on GitHub-hosted `ubuntu-latest` runners: `go-ci` (gofmt check, vet, `CGO_ENABLED=0 go test -race ./...`, build), `package-stream` validation, GHCR image build/push (main, tags, dispatch), and GitHub release on version tags. Every workflow step is defined in this repository and runs on GitHub-hosted runners.

## Research scope and behavioral reference

This provider was designed from a focused Phase 1 research scope covering Home Assistant config flows, options flows, Assist pipelines, entity exposure, users/auth, and area registry APIs:

- **Behavioral reference (MPL-2.0, reference only — no code copied):** [`toelke/terraform-provider-homeassistant`](https://github.com/toelke/terraform-provider-homeassistant), especially its scoped specs [`spec/integrations.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/integrations.md), [`spec/assist.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/assist.md), [`spec/users.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/users.md), and [`spec/registries.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/registries.md).
- **Home Assistant API behavior verified against:** [`home-assistant/core`](https://github.com/home-assistant/core) (`config/config_entries.py`, `helpers/data_entry_flow.py`, `components/config/auth.py`, `components/assist_pipeline/pipeline.py`, `components/homeassistant/exposed_entities.py`, `components/config/area_registry.py`) and the [WebSocket API docs](https://developers.home-assistant.io/docs/api/websocket/).
- **Crossplane provider patterns (Apache-2.0):** `HolyBitsLLC/provider-vaultwarden` and `HolyBitsLLC/provider-hermes` (package-stream contract, SafeStart gating, ProviderConfig resolution, reconciler setup).

## License

Apache-2.0. See [LICENSE](LICENSE).
