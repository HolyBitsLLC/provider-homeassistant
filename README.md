# provider-homeassistant

A native [Crossplane](https://www.crossplane.io/) provider for declarative Home Assistant configuration. It is **not** an Upjet/Terraform provider: it is a small controller built directly on `crossplane-runtime/v2`, `controller-runtime`, and the Home Assistant REST and WebSocket APIs.

- API group: `homeassistant.holybitsllc.io`
- Version: `v1alpha1`
- License: Apache-2.0
- Package image: `harbor.dittmanfamily.com/holybitsllc/provider-homeassistant`

## Overview

The provider manages the following Home Assistant configuration resources:

| Kind | Scope | External name | What it manages |
| --- | --- | --- | --- |
| `Integration` | Namespaced | Home Assistant config `entry_id` (set after create, or supplied via annotation for adoption) | A config entry created through its config flow; title and disabled state; deletion. |
| `IntegrationOptions` | Namespaced | Config `entry_id` | Options of an existing config entry through its options flow. Delete is a no-op. |
| `AssistPipeline` | Namespaced | Pipeline ULID `id` | Full CRUD of an Assist pipeline via `assist_pipeline/pipeline/*`. |
| `PreferredAssistPipeline` | Namespaced | fixed `preferred` | Selects the singleton preferred Assist pipeline. Delete forgets only. |
| `EntityExposure` | Namespaced | `entityId` | Assist exposure flags for the listed assistants only. |
| `User` | Namespaced | Home Assistant `user_id` | A user, its system group, active/local-only flags, and an optional password login. |
| `Area` | Namespaced | Area registry `area_id` | Full CRUD of an area registry entry. |
| `LongLivedToken` | Namespaced | `metadata.name` (default; not HA-adoptable) | Mints a long-lived access token for a password-login user via the login flow and self-service WebSocket command; writes it only to `writeConnectionSecretToRef`; best-effort revocation on delete. |
| `EntitySettings` | Namespaced | `entityId` | Registry overrides (name, icon, area, labels, aliases, hidden, disabled) for an existing entity. Delete is a no-op. |
| `DeviceSettings` | Namespaced | `deviceId` | Registry overrides (nameByUser, area, labels, disabled) for an existing device. Delete is a no-op. |
| `Floor` | Namespaced | Floor registry `floor_id` | Full CRUD of a floor registry entry. |
| `Label` | Namespaced | Label registry `label_id` | Full CRUD of a label registry entry. |
| `ExposeNewEntities` | Namespaced | `assistant` | Singleton expose-new-entities setting for one Assist assistant. Delete is a no-op. |
| `IntegrationSubentry` | Namespaced | `<entry_id>/<subentry_id>` | Creates a config subentry through its subentry flow; observes/title-updates via `config_entries/subentries/*`; deletes the subentry. |
| `InputBoolean` | Namespaced | `input_boolean_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_boolean` helper via `input_boolean/*`. |
| `InputButton` | Namespaced | `input_button_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_button` helper via `input_button/*`. |
| `InputDatetime` | Namespaced | `input_datetime_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_datetime` helper via `input_datetime/*`. |
| `InputNumber` | Namespaced | `input_number_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_number` helper via `input_number/*`. |
| `InputSelect` | Namespaced | `input_select_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_select` helper via `input_select/*`. |
| `InputText` | Namespaced | `input_text_id` (set after create, or supplied via annotation for adoption) | Full CRUD of an `input_text` helper via `input_text/*`; `initial` never written to status/errors. |
| `Counter` | Namespaced | `counter_id` (set after create, or supplied via annotation for adoption) | Full CRUD of a `counter` helper via `counter/*`. |
| `Timer` | Namespaced | `timer_id` (set after create, or supplied via annotation for adoption) | Full CRUD of a `timer` helper via `timer/*`. |
| `Schedule` | Namespaced | `schedule_id` (set after create, or supplied via annotation for adoption) | Full CRUD of a weekly `schedule` helper via `schedule/*`. |
| `Automation` | Namespaced | `configId` (`automations.yaml` `id`) | Full CRUD of one YAML-backed automation via `/api/config/automation/config/{config_key}`; full config JSON compared semantically. |
| `Script` | Namespaced | `configId` (`scripts.yaml` slug key) | Full CRUD of one YAML-backed script via `/api/config/script/config/{config_key}`; full config JSON compared semantically. |
| `Scene` | Namespaced | `configId` (`scenes.yaml` `id`) | Full CRUD of one YAML-backed scene via `/api/config/scene/config/{config_key}`; full config JSON compared semantically. |
| `Person` | Namespaced | generated person `id` | Storage person profile and device trackers via `person/*`; YAML persons rejected. |
| `EntityLabel` | Namespaced | `<entityId>/<labelId>` | Adds/removes one label on an existing entity, preserving all other labels. |
| `DeviceLabel` | Namespaced | `<deviceId>/<labelId>` | Adds/removes one label on an existing device, preserving all other labels. |
| `Dashboard` | Namespaced | `urlPath` | Storage-mode dashboard metadata and optional config via `lovelace/dashboards/*` and `lovelace/config*`; YAML dashboards rejected. |
| `LovelaceResource` | Namespaced | generated resource `id` | Storage-mode Lovelace resources via `lovelace/resources/*`; YAML resource mode rejected. |
| `EnergyPreferences` | Namespaced | fixed `default` | Singleton energy preferences via `energy/get_prefs` and `energy/save_prefs`; Delete is a no-op. |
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
- WebSocket commands open a dedicated connection, perform `auth_required` → `auth` → `auth_ok`, send one command with an incrementing id, ignore unrelated events, and close the connection. A connect-per-operation design avoids shared-socket concurrency bugs.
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

The public repository runs **CI only** on GitHub-hosted runners
(`.github/workflows/ci.yml`). The installable Crossplane package image is built
and pushed to the self-hosted **Harbor** registry by the PRIVATE
`HolyBitsLLC/harvester-argo` workflow `release-public-provider.yml` on the
estate build runner:

- image: `harbor.dittmanfamily.com/holybitsllc/provider-homeassistant:<version>`
- immutable sibling tag: `sha-<full source commit>`

This repository does not publish to GHCR.

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-homeassistant
spec:
  package: harbor.dittmanfamily.com/holybitsllc/provider-homeassistant:v0.1.0
  packagePullSecrets:
    - name: harbor-image-pull-secret
```

Use an immutable version tag (or digest) in production. The package ships its CRDs, so no separate CRD apply is required.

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
- Long-lived access tokens for non-admin users are managed separately by `LongLivedToken` (see below).

### `Area`

Full CRUD of the Home Assistant area registry via `config/area_registry/*`. `spec.forProvider`: `name` (required), optional `aliases`, `floorId`, `icon`, `labels`, `picture`, `temperatureEntityId`, `humidityEntityId`. `external-name` is the HA-generated `area_id`. Observe compares aliases/labels as sets and nullable fields by value. Create omits null-only `floor_id`/`icon` (HA's create schema rejects null there); Update sends explicit nulls to clear nullable settings. Delete tolerates an already-missing area.

### `LongLivedToken`

Mints a Home Assistant long-lived access token for a managed password-login user and writes it **only** to a Crossplane connection Secret. This enables fully declarative, non-admin Home Assistant access tokens for consumers such as `provider-hermes` without placing tokens in Kubernetes specs or status.

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `username` (required) | Home Assistant username of the target user (for example the `hermes` `User` created by this provider). |
| `passwordSecretRef` (required) | `{name, key, namespace?}` of a Secret holding that user's password. `namespace` defaults to the managed resource's namespace. |
| `clientName` | `client_name` stored on the token and used to find it for revocation. Defaults to `Crossplane`. |
| `lifespanDays` | Token lifespan in days requested from Home Assistant. Defaults to `365` (minimum 1). |

`spec.writeConnectionSecretToRef.name` is **required** (enforced by CRD CEL validation and the controller); the connection Secret is created in the managed resource's namespace. The controller uses crossplane-runtime v2's default local connection publisher (`NewAPILocalSecretPublisher` wired by `managed.NewReconciler`) to publish the returned `ConnectionDetails`:

| Connection Secret key | Description |
| --- | --- |
| `token` | The minted long-lived access token (secret). |
| `username` | Target Home Assistant username. |
| `client_name` | Effective `clientName`. |

Authentication flow against the ProviderConfig base URL (verified against Home Assistant 2026.12):

1. `POST /auth/login_flow` (root path, unauthenticated) with `{"client_id": "<baseURL>/", "handler": ["homeassistant", null], "redirect_uri": "<baseURL>/"}`. The client_id is the normalized ProviderConfig base URL with a trailing slash so it passes Home Assistant's IndieAuth origin check.
2. `POST /auth/login_flow/{flow_id}` with `{"client_id", "username", "password"}`; additional username/password forms are walked automatically. Additional steps requiring other fields (for example MFA codes) are unsupported and return a clear error.
3. `POST /auth/token` (form-encoded `grant_type=authorization_code&code=...&client_id=...`) to obtain the target user's short-lived access token.
4. WebSocket as the target user: `auth/long_lived_access_token {lifespan, client_name}` returns the token value; `auth/refresh_tokens` is listed before/after to record the new refresh token ID in status (never the token value). The temporary password-login session refresh token is revoked best-effort via `/auth/revoke`.
5. The token value is never written to status, events, logs, or errors. Status reports `username`, `clientName`, `lifespanDays`, `secretName`, `issuedTime`, `refreshTokenId`, and password Secret metadata (`passwordSecretRef`, `passwordSecretResourceVersion`).

Behavior:

- **Observe** reads the connection Secret via the Kubernetes client and checks for a non-empty `token`. It does not call Home Assistant, so the token is not re-minted on every poll. An existing token with matching identity is up to date; missing non-secret keys are healed via the publisher. Missing/empty connection Secret after a token was previously issued (status has a username) marks the resource as existing and drifted, so **Update** mints a fresh token and overwrites the connection Secret.
- **Rotation:** spec changes affecting token identity (`username`, `clientName`, `lifespanDays`) or a change to the referenced password Secret (`resourceVersion` or reference identity) mark drift. Update logs in with the current password Secret, mints a new token, revokes the previous refresh token by recorded ID best-effort, and overwrites the connection Secret. If the password Secret is missing/empty or login fails, Update returns an error and the previous connection Secret is left intact.
- **Adoption:** `crossplane.io/external-name` defaults to `metadata.name`; Home Assistant cannot read a token value back, so an arbitrary existing token cannot be adopted. Pointing `writeConnectionSecretToRef` at an existing controller-owned Secret with a non-empty `token` (and matching `username`/`client_name`) establishes a baseline identity.
- **Delete** is best-effort: it logs in as the target user with the current `passwordSecretRef`, lists `auth/refresh_tokens`, finds the recorded refresh token ID (or the newest `long_lived_access_token` matching `clientName`), and calls `auth/delete_refresh_token`. If the password Secret or credentials are unavailable or login fails, the failure is logged and deletion continues so it can never block indefinitely; the connection Secret is removed by owner-reference garbage collection.
- **Limitations:** requires the target user to have a Home Assistant username/password login (for example via `User`'s `username` + `passwordSecretRef`, which needs the owner token to set up). MFA/additional login steps are unsupported. Token validity cannot be observed from Home Assistant; if a token is revoked out-of-band, the connection Secret is not refreshed until the resource is updated or recreated. The ProviderConfig still requires a credential token, but `LongLivedToken` only uses its base URL/TLS/timeout settings; all Home Assistant authentication for this resource is done as the target user.

### `EntitySettings`

Manages registry overrides of an existing Home Assistant entity via `config/entity_registry/get` and `config/entity_registry/update`. Home Assistant entities are integration-owned; this resource never creates or deletes entities.

`spec.forProvider`: `entityId` (required; external-name), optional `name`, `icon`, `areaId`, `labels` ([]string complete list), `aliases` ([]string complete list), `hidden` (*bool), `disabled` (*bool).

- **Only fields present in the spec are managed.** Omitted fields are never sent to Home Assistant. An explicit empty list for `labels` or `aliases` clears those lists; setting `name`, `icon`, or `areaId` to `""` sends an explicit null to clear the override. `hidden`/`disabled` map to `hidden_by`/`disabled_by` `"user"` (true) or null (false), matching Home Assistant's update schema.
- **Create/adoption** sets `external-name` to `entityId` and verifies the entity exists; a missing entity returns a clear error (no entity creation). Overrides are applied by the subsequent Observe/Update cycle. Provide `crossplane.io/external-name: <entityId>` to adopt; `entityId` is immutable.
- **Observe** compares only managed fields (labels/aliases as sets) and reports `entityId`, `registryId`, `platform`, `originalName`, and the observed override values in status.
- **Update** sends only present fields; Home Assistant may require a config entry reload or restart when enabling a disabled entity.
- **Delete is a no-op**: the entity and its current overrides remain in Home Assistant (documented so destroying the CR does not silently rename/clear integration entities).
- **Limitations:** computed-name alias entries (returned as `null` by Home Assistant) are not representable in the `[]string` spec and are cleared when `aliases` is managed; label IDs that do not exist are filtered by Home Assistant and will show as drift until created.

### `DeviceSettings`

Manages registry overrides of an existing Home Assistant device via `config/device_registry/list` and `config/device_registry/update`.

`spec.forProvider`: `deviceId` (required; external-name), optional `nameByUser`, `areaId`, `labels` ([]string complete list), `disabled` (*bool).

- Same semantics as `EntitySettings`: only present fields are managed, empty strings for `nameByUser`/`areaId` clear overrides, explicit empty `labels` clears labels, `disabled` maps to `disabled_by` `"user"`/null.
- **Observe** lists devices, requires the device to exist (clear error otherwise), and reports `deviceId`, `name`, `nameByUser`, `areaId`, `labels`, `disabled`.
- **Create** adopts the existing device and sets `external-name` to `deviceId`; `deviceId` is immutable.
- **Delete is a no-op**: the device and its current overrides remain in Home Assistant.

### `Floor`

Full CRUD of the Home Assistant floor registry via `config/floor_registry/list`, `create`, `update`, and `delete`. `spec.forProvider`: `name` (required), optional `aliases`, `icon`, `level`. `external-name` is the Home Assistant-generated `floor_id` set on Create. Observe compares aliases as a set and nullable icon/level by value; Update sends all fields (null clears icon/level). Status reports `floorId`, `name`, `aliases`, `icon`, `level`. Duplicate names are rejected by Home Assistant and surfaced as clear create/update errors. Delete tolerates an already-missing floor.

### `Label`

Full CRUD of the Home Assistant label registry via `config/label_registry/list`, `create`, `update`, and `delete`. `spec.forProvider`: `name` (required), optional `color`, `description`, `icon`. `external-name` is the Home Assistant-generated `label_id` set on Create. Nullable fields compare by value and null clears them; status reports `labelId`, `name`, `color`, `description`, `icon`. Duplicate names are surfaced as clear errors. Delete tolerates an already-missing label.

### `ExposeNewEntities`

Manages the singleton `expose_new_entities` setting for one Assist assistant via `homeassistant/expose_new_entities/get` and `/set`. `spec.forProvider`: `assistant` (enum `conversation`, `cloud.google_assistant`, `cloud.alexa`; external-name) and `exposeNew` (bool). Observe gets the current value and reports it in status; Create/Update call `set`; **Delete is a no-op** that forgets the resource and leaves Home Assistant's setting unchanged. `assistant` is immutable (matched against external-name).

### `IntegrationSubentry`

Manages a Home Assistant config subentry through its subentry flow.

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `entryId` (required) | Owning config `entry_id`. Immutable. |
| `subentryType` (required) | Integration-defined subentry type. Immutable. |
| `steps` | Create-time map of `step_id` → form fields (same shape as `Integration`; menu steps use `{"next_step_id": "<option>"}`). Required when creating unless the flow completes without a form; optional on adoption. |
| `sensitiveStepsSecretRef` | Optional Secret key selector holding a JSON object merged over `steps` (sensitive fields win). Values never appear in status, events, or logs. |
| `title` | Optional managed title override applied via WebSocket `config_entries/subentries/update`. Omitted means observed but not managed. |

Behavior:

- `external-name` is `<entry_id>/<subentry_id>`, set after Create or supplied via annotation for adoption (`entryId` must match).
- **Observe** lists subentries via WebSocket `config_entries/subentries/list`, checks type/title, records `stepsHash` (public `steps` only) on adoption/creation, and errors if `steps` changed after creation (Home Assistant subentry data cannot be updated in place by this resource). Status reports `entryId`, `subentryId`, `subentryType`, `title`, `uniqueId`, `stepsHash`.
- **Create** walks the REST subentry flow (`POST /api/config/config_entries/subentries/flow` with `{"handler": [entry_id, subentry_type]}`, then `POST`/`GET` flow steps, aborting on failure). Because Home Assistant's create-entry response does not include the new `subentry_id`, the controller lists subentries before/after and selects the new entry by type, unique ID, and title; if it cannot uniquely identify the new subentry it returns an error (retry may then create a duplicate — an upstream API limitation).
- **Update** changes `title` via `config_entries/subentries/update`; step changes are rejected.
- **Delete** calls WebSocket `config_entries/subentries/delete`; an already-missing subentry/entry is treated as deleted.
- **Limitations:** reconfigure and options flows for subentries are not implemented (only user create flows and title updates); sensitive step changes cannot be detected via `stepsHash`; concurrent creations of the same subentry type can make new-subentry identification ambiguous.

### Storage helpers (`InputBoolean`, `InputButton`, `InputDatetime`, `InputNumber`, `InputSelect`, `InputText`, `Counter`, `Timer`, `Schedule`)

These nine managed resources share Home Assistant's storage-collection WebSocket protocol: `<domain>/list`, `<domain>/create`, `<domain>/update`, and `<domain>/delete` (verified against Home Assistant core tag `2026.12.2`: `homeassistant/helpers/collection.py` and each component's `__init__.py`). A list item carries its server-generated ID in the `id` field; `create`/`update` return the stored item, and `update`/`delete` send the ID as `<domain>_id` (`input_boolean_id`, `input_button_id`, `input_datetime_id`, `input_number_id`, `input_select_id`, `input_text_id`, `counter_id`, `timer_id`, `schedule_id`). Mutating commands require an admin/owner token.

Common behavior:

- **external-name is never defaulted to `metadata.name`.** Helper IDs are generated by Home Assistant from the configured name (slugified, with `_2`, `_3`, … suffixes on collisions) and can differ from Kubernetes names. **Create** sets `crossplane.io/external-name` only to the ID returned by Home Assistant (a create response without an ID is an error and leaves external-name unset). **Adoption** works by setting `crossplane.io/external-name` to an existing helper ID; Observe lists the collection, finds the item by ID, and compares the spec. A non-empty external-name that is not in the collection is treated as missing.
- **Observe** calls `<domain>/list`, matches external-name, and writes `status.atProvider.id`, `name`, and the other non-secret observed fields listed below. **Update** sends the full desired field set (with Home Assistant defaults normalized in comparisons) when any observed field drifts. Unset optional fields are omitted from the WebSocket payload so Home Assistant applies its defaults on create and resets/clears them on update (for `counter`, nullable `maximum`/`minimum` are sent as explicit `null` to clear). **Delete** calls `<domain>/delete` and removes the helper; a missing helper (`not_found`, or confirmed absent by listing) is a no-op, and Delete with no external-name is a no-op.
- **`initial` fields are Home Assistant storage fields** and are compared for drift on every helper that supports them. `InputText` treats `initial` as potentially sensitive (especially with `mode: password`): it is never written to status, events, logs, or error messages, and Home Assistant errors that echo the value are redacted. For all other helpers, observed `initial` is included in status.
- CRD validation rejects invalid enums/bounds early (`InputDatetime` requires at least one of `hasDate`/`hasTime` to be true; `InputNumber` requires `min < max`; `InputText` requires `min <= max`); controllers also validate before calling Home Assistant (including options uniqueness/initial membership for `InputSelect`, time ranges and scalar `data` values for `Schedule`, and duration syntax for `Timer`).

| Kind | WS domain | `spec.forProvider` | `status.atProvider` (besides `id`, `name`) | Notes |
| --- | --- | --- | --- | --- |
| `InputBoolean` | `input_boolean` | `name` (required), `initial` (`*bool`, HA default `false`), `icon` (`*string`) | `initial`, `icon` | — |
| `InputButton` | `input_button` | `name` (required), `icon` (`*string`) | `icon` | — |
| `InputDatetime` | `input_datetime` | `name` (required), `hasDate` (`*bool`, default `false`), `hasTime` (`*bool`, default `false`), `icon` (`*string`), `initial` (`*string`) | `hasDate`, `hasTime`, `icon`, `initial` | At least one of `hasDate`/`hasTime` must be true. `initial` format: only date `"YYYY-MM-DD"`, only time `"HH:MM:SS"`, both `"YYYY-MM-DD HH:MM:SS"` (Home Assistant `parse_initial_datetime`). |
| `InputNumber` | `input_number` | `name` (required), `min` (required float64), `max` (required float64), `initial` (`*float64`), `step` (`*float64`, default `1`, must be > 0), `icon` (`*string`), `unitOfMeasurement` (`*string`), `deviceClass` (`*string`), `mode` (`box`\|`slider`, default `slider`) | `min`, `max`, `initial`, `step`, `icon`, `unitOfMeasurement`, `deviceClass`, `mode` | `initial` must be within `min`/`max`; HA validates `deviceClass` unit compatibility. HA 2026.12 drops persisted `initial` when loading storage, so drift may be re-applied once after a Home Assistant restart. |
| `InputSelect` | `input_select` | `name` (required), `options` (`[]string`, required, non-empty, unique), `initial` (`*string`, must be one of `options`), `icon` (`*string`) | `options`, `initial`, `icon` | Option order is preserved and compared in order. |
| `InputText` | `input_text` | `name` (required), `min` (`*int`, default `0`, 0–255), `max` (`*int64`, default `100`, 1–255), `initial` (`*string`, default `""`), `icon` (`*string`), `unitOfMeasurement` (`*string`), `pattern` (`*string`), `mode` (`text`\|`password`, default `text`) | `min`, `max`, `icon`, `unitOfMeasurement`, `pattern`, `mode` | **`initial` is never in status, events, logs, or error strings** (it is compared for drift). Validation of initial length uses a value-free error message; HA errors containing the value are redacted in the client. |
| `Counter` | `counter` | `name` (required), `icon` (`*string`), `initial` (`*int64`, default `0`), `maximum` (`*int64`, optional), `minimum` (`*int64`, optional), `restore` (`*bool`, default `true`), `step` (`*int64`, default `1`, minimum `1`) | `icon`, `initial`, `maximum`, `minimum`, `restore`, `step` | Omitted `maximum`/`minimum` mean unbounded and are sent as `null` to clear. |
| `Timer` | `timer` | `name` (required), `icon` (`*string`), `duration` (`*string`, HA default `"0:00:00"`), `restore` (`*bool`, default `false`) | `icon`, `duration`, `restore` | `duration` uses HA time-period syntax `"HH:MM"`, `"HH:MM:SS"`, or `"HH:MM:SS.F"` (e.g. `"00:05:00"`). HA stores/formats it as `"H:MM:SS"`; drift comparison is by value, not string. |
| `Schedule` | `schedule` | `name` (required), `icon` (`*string`), `monday`…`sunday` (`[]ScheduleTimeRange`, default `[]`) | `icon`, `monday`…`sunday` | Each range is `{from, to, data?}`: `from`/`to` are 24-hour `"HH:MM:SS"` (or `"HH:MM"`) times; `"24:00:00"` is allowed for `to`; `from < to`; ranges within a day must not overlap. `data` is an optional map of string → string/boolean/number metadata (modeled as `map[string]apiextensionsv1.JSON` in the CRD so scalar JSON types round-trip). HA normalizes times to `"HH:MM:SS"` and sorts ranges by `from`; the controller compares times by value, sorts ranges, and compares `data` as canonical JSON, so nil/`[]` days and `"HH:MM"`/`"HH:MM:SS"` forms do not drift. |

Example weekly schedule shape:

```yaml
spec:
  forProvider:
    name: Work Schedule
    monday:
      - from: "08:00:00"
        to: "12:00:00"
        data:
          mode: focus
      - from: "13:00:00"
        to: "17:00:00"
    tuesday: []
```
### `Automation`

Manages one automation in Home Assistant's YAML-backed `automations.yaml` store through the admin REST endpoint `/api/config/automation/config/{config_key}` (verified against Home Assistant 2026.12.2 `components/config/automation.py` and `components/config/view.py`).

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `configId` (required) | Home Assistant automation config key (the `id` stored in `automations.yaml`). Also the `external-name`. Immutable; a mismatch between `external-name` and `configId` is an error. |
| `config` (required) | Full automation configuration JSON object (`alias`, `triggers`, `conditions`, `actions`, `mode`, `variables`, ...). |

Behavior:

- **Home Assistant id handling:** the REST POST handler starts with `{id: config_key}` and then merges the posted object over it (`updated_value.update(new_value)`), so a posted `id` overrides the URL key. The provider inserts `id: <configId>` when `config.id` is omitted and rejects a `config.id` that is present but differs from `configId`. **Script** uses a keyed map and has no embedded id; **Scene** has the same id behavior as Automation.
- **REST operations:** Observe calls `GET /api/config/automation/config/{config_key}` (404 means absent). Create and Update call `POST` with the config object (`{"result": "ok"}` on success; Home Assistant validates it, writes it, triggers automation reload, and returns structured validation errors as HTTP 400). Delete calls `DELETE`; Home Assistant returns HTTP 400 `Resource not found` for a missing entry, which the provider confirms with GET and treats as already deleted. POST/DELETE trigger Home Assistant's reload hook; deleting also removes the automation entity registry entry.
- **Drift comparison and HA rewrites:** Home Assistant validates posted automation config in place, rewriting legacy top-level keys `trigger`/`condition`/`action` to `triggers`/`conditions`/`actions` and legacy action `service` to `action` before writing YAML. The provider compares the prepared desired config and the observed config semantically (JSON key order ignored) after the same rewrites, so a config using the legacy keys does not hot-loop. Other normalization Home Assistant may perform in future versions can still appear as drift; use the canonical keys/action names to avoid relying on the rewrite compatibility layer.
- **Status:** `configId`, observed `alias` and `description` only. The full config is user-authored and may contain arbitrary data; it is never written to status, events, logs, or error messages.
- **Adoption:** set `crossplane.io/external-name` to the existing automation `id`. Create sets `external-name` after a successful POST.
- **Not managed:** the runtime enabled/disabled state of the automation entity (entity registry override / `automation.turn_on`/`turn_off`) is not managed. Deleting a CR deletes the automation definition from HA.

### `Script`

Manages one script in `scripts.yaml` through `/api/config/script/config/{config_key}` (`components/config/script.py`).

`spec.forProvider`: `configId` (required; Home Assistant script object_id/slug and `external-name`, immutable) and `config` (required full script configuration JSON object: `alias`, `sequence`, `mode`, `fields`, ...).

- **REST operations:** same GET/POST/DELETE semantics as Automation. `config_key` is validated by Home Assistant's `cv.slug` (and reserved object ids `turn_on`, `turn_off`, `toggle`, `reload` are rejected). POST reloads all scripts; Delete reloads scripts and removes the script entity entry. Missing DELETE (HTTP 400) is confirmed via GET and treated as deleted.
- **No id injection:** scripts are keyed by the map key; the provider posts the config object unchanged (and rejects non-object config). Home Assistant's action validation rewrites legacy action `service` to `action` in place before writing; the provider normalizes that rewrite for semantic comparison.
- **Status:** `configId`, observed `alias` and `description`; full config never appears in status/logs/events/errors.
- **Adoption:** annotation `crossplane.io/external-name: <configId>`.

### `Scene`

Manages one scene in `scenes.yaml` through `/api/config/scene/config/{config_key}` (`components/config/scene.py`).

`spec.forProvider`: `configId` (required; scene config key/`id` and `external-name`, immutable) and `config` (required full scene configuration JSON object: `name`, `entities`, ...).

- **REST operations:** same GET/POST/DELETE semantics. POST validates against Home Assistant's scene platform schema, writes the scene, and reloads scenes. Like Automation, Home Assistant writes `id: config_key` when absent and lets a posted `id` override it, so the provider inserts `id: <configId>` when omitted and rejects a conflicting `config.id`. Missing DELETE (HTTP 400) is treated as deleted after GET confirmation; deleting also removes the scene entity registry entry.
- **Status:** `configId` and observed `name`; full config never appears in status/logs/events/errors.
- **Adoption:** annotation `crossplane.io/external-name: <configId>`.

### `Person`

Manages an entry of the Home Assistant person storage collection via WebSocket `person/list`, `person/create`, `person/update`, and `person/delete` (`components/person/__init__.py` + `helpers/collection.py`).

`spec.forProvider`: `name` (required), optional `userId` (linked Home Assistant user), optional `deviceTrackers` (list of `device_tracker.*` entity IDs).

- **List format:** `person/list` returns `{"storage": [...], "config": [...]}`. Only `storage` persons are manageable. `person/create`/`update`/`delete` use `person_id`; create/update payloads send `name`, `user_id` (explicit JSON null clears it), and `device_trackers` (explicit `[]` clears it). Home Assistant derives the generated person id by slugifying the name (with `_2`-style suffixes on collision); Create stores it as `external-name`.
- **Desired state:** omitted/empty `userId` means "no linked user" and clears any existing link on Update. `deviceTrackers` is the full desired set (compared as a set ignoring order, omitted/empty clears). The person `picture` field is not managed and is preserved on Update (never sent). Home Assistant validates that a linked user exists and is not already linked to another person; `invalid_info`/validation errors are surfaced.
- **Observe/CRUD:** Observe checks `storage` by `external-name`; if the id is found in the YAML `config` list instead, the controller returns a clear read-only error. Missing storage person is treated as absent by Observe; Delete tolerates `not_found` (already missing). Status reports `id`, `name`, `userId`, `deviceTrackers` (no secrets).
- **Adoption:** annotation `crossplane.io/external-name: <person_id>`.

### `EntityLabel` and `DeviceLabel`

Manage membership of one label on an existing entity or device, preserving all other labels.

`spec.forProvider`: `entityId` + `labelId` (EntityLabel) or `deviceId` + `labelId` (DeviceLabel); both required and immutable. `external-name` is `<entityId>/<labelId>` or `<deviceId>/<labelId>` (Kubernetes external-name annotations accept `/`; neither part may contain `/`). Adoption uses the same `<id>/<labelId>` annotation and must match the spec.

- **API interactions:** EntityLabel uses `config/entity_registry/get` and `config/entity_registry/update`; DeviceLabel uses `config/device_registry/list` (lookup via `GetDevice`) and `config/device_registry/update`. Only the full `labels` list is sent, built by reading current labels and appending/removing just `labelId`; all other labels and their order are preserved. The entity/device itself is never created or deleted.
- **Create/Update:** verify the entity/device exists (clear error if missing), add `labelId` if absent, send existing labels + `labelId`. Home Assistant silently drops label IDs that do not exist in the label registry; the controller verifies the returned labels contain `labelId` and returns an error telling you to create the `Label` first instead of hot-looping.
- **Observe:** checks membership; status reports `entityId`/`deviceId`, `labelId`, and all currently observed `labels`. Available when membership exists; drift when the label is absent.
- **Delete:** removes only `labelId` while preserving all other labels; a missing entity/device, missing membership, or entity/device `not_found` is a no-op. The entity/device itself is never deleted.
- **Limitations:** Home Assistant's update API takes the complete labels list, so this is a read-modify-write. Concurrent external label changes between the read and update can be overwritten; separate `EntityLabel`/`DeviceLabel` resources for different labels on the same entity/device can race (reconciliation converges, but retries may be needed).

### `Dashboard`

Manages a storage-mode Home Assistant Lovelace dashboard through `lovelace/dashboards/*`, and optionally its dashboard config through `lovelace/config` / `lovelace/config/save` (verified against Home Assistant 2026.12.2 `components/lovelace/__init__.py`, `dashboard.py`, `websocket.py`, `const.py`).

`spec.forProvider`:

| Field | Description |
| --- | --- |
| `urlPath` (required) | Dashboard `url_path` and `external-name`; immutable. Home Assistant storage dashboard creation requires a hyphen in `url_path` unless `allow_single_word` is passed (this provider does not pass it, so single-word creates fail with a clear error; existing single-word storage dashboards can be adopted via `external-name`). |
| `title` (required) | Dashboard title. |
| `icon` | Optional mdi icon. Omitted = not managed (Create omits it so HA defaults; Update preserves it). Set to `""` to clear the icon (Update sends JSON null; HA removes the key). |
| `showInSidebar` | Optional bool. Omitted = not managed (HA defaults to `true` on create; Update preserves it). |
| `requireAdmin` | Optional bool. Omitted = not managed (HA defaults to `false` on create; Update preserves it). |
| `config` | Optional dashboard config JSON object. Omitted = the provider never saves or deletes the stored config (it still reads presence for status). Present = semantic JSON comparison and save via `lovelace/config/save`. |

Behavior:

- **Metadata API:** `lovelace/dashboards/list` returns dashboard configs including both storage (`mode: storage`) and YAML (`mode: yaml`) dashboards. `lovelace/dashboards/create` requires `url_path` and `title`, accepts optional `icon`, `show_in_sidebar`, `require_admin`; HA derives `id` from `url_path` and rejects duplicate url paths (`url_already_exists`). `lovelace/dashboards/update` requires `dashboard_id` and accepts `title`, `icon` (null clears), `show_in_sidebar`, `require_admin`. `lovelace/dashboards/delete` requires `dashboard_id`. Mutating commands require an admin token.
- **Storage-mode only:** YAML dashboards (listed with `mode: yaml`) are rejected on Observe/Update/Delete and are never targeted. The default `lovelace` storage dashboard appears as a storage entry after HA migrates it; creating `urlPath: lovelace` is rejected (the provider requires a hyphen on create, and HA also refuses a duplicate panel), adopting it is allowed when listed as storage, and deleting it removes its stored config while HA re-registers its built-in default panel. `allow_single_word` is not exposed.
- **Config API:** `lovelace/config {url_path, force: false}` returns the stored config object or WebSocket error `config_not_found` (`No config found.`, treated as config absent). `lovelace/config/save {url_path, config}` saves the object. `lovelace/config/delete` exists in the HA client (missing config is a no-op) but Dashboard Delete uses `lovelace/dashboards/delete`, whose collection change listener in HA removes the dashboard's stored config as well.
- **Create/Update/Delete flow:** Create creates the dashboard and stores `external-name` immediately, then saves `config` if provided (a config-save failure leaves `external-name` set so retry observes the dashboard and saves config via Update without creating a duplicate). Update always sends managed metadata (`title`, plus non-nil optional fields) and saves `config` when provided; omitted metadata fields and omitted `config` are left unchanged. Delete refuses YAML dashboards and calls `lovelace/dashboards/delete` (config is deleted by HA).
- **Observe/status:** compares title, any specified icon/sidebar/admin fields, and (when `config` is set) normalized JSON config; missing config with desired config is drift. Status reports `id`, `urlPath`, `title`, `icon`, `mode`, `showInSidebar`, `requireAdmin`, and `configPresent`. The dashboard config itself is user-authored and never copied to status/logs/events/errors.

### `LovelaceResource`

Manages a storage-mode Lovelace resource via `lovelace/resources/list`, `create`, `update`, and `delete`, with resource mode checked via `lovelace/info` (`components/lovelace/const.py`, `resources.py`, `websocket.py`, `helpers/collection.py`).

`spec.forProvider`: `url` (required, string) and `resType` (required, enum `js`, `css`, `module`, `html`; verified against HA `RESOURCE_TYPES`). Both are mutable via update.

- **Request/response shape:** `lovelace/resources/create` takes `res_type` (enum) and `url` and returns the created item with generated `id`, `type`, `url`; the provider accepts `id` as `external-name` and verifies it is non-empty. `lovelace/resources/update` takes `resource_id`, optional `res_type`, and `url` (the provider sends all three). `lovelace/resources/delete` takes `resource_id`; `not_found` is treated as already deleted. `lovelace/resources/list` returns `[{id, url, type}]` (also available as legacy `lovelace/resources`).
- **Storage mode only:** Observe/Create/Update check `lovelace/info` (`resource_mode`) and return a clear error when mode is `yaml`; YAML-mode resources are read-only and out of scope. Delete in YAML mode is a no-op that never issues a mutating command.
- **Create/adoption lookup:** with no `external-name`, Create lists existing resources before creating: an exact `(url, resType)` match is adopted (external-name set to its existing id, no create issued). A resource with the same URL but a different type is refused with an error instead of creating a URL duplicate. If none matches, Create calls `lovelace/resources/create` and sets `external-name` from the returned `id`. Adoption by annotation `crossplane.io/external-name: <resource_id>` also works.
- **Observe/status:** matches `external-name` to resource `id`; drift is URL or type mismatch. Status reports `id`, `url`, and `resType` (from HA's `type` field).

### `EnergyPreferences`

Manages Home Assistant's singleton energy preferences via WebSocket `energy/get_prefs` and `energy/save_prefs` (`components/energy/websocket_api.py`, `components/energy/data.py`).

`spec.forProvider`:

| Field | HA key | Description |
| --- | --- | --- |
| `energySources` | `energy_sources` | Optional list of arbitrary energy source objects (grid, solar, home, battery, gas, water). |
| `deviceConsumption` | `device_consumption` | Optional list of individual device energy consumption objects. |
| `deviceConsumptionWater` | `device_consumption_water` | Optional list of water device consumption objects. |
| `deviceConsumptionGas` | `device_consumption_gas` | Optional list of gas device consumption objects. |

`external-name` is the fixed singleton value `default`. Each field is a pointer to a list so omission is distinguishable from an empty list: omitted fields are **not sent** to `energy/save_prefs` and Home Assistant's `async_update` leaves keys absent from the update unchanged; an explicit empty list (`[]`) sends `[]` and clears that field. Every list element must be a JSON object (validated by the provider and Home Assistant's schemas; errors never echo element contents).

- **Observe:** `energy/get_prefs` returns WS error `not_found` (`No prefs`) when preferences were never saved; this is treated as absent so Create initializes them. Otherwise only fields present in the spec are compared semantically. Home Assistant normalizes saved values: its schemas store explicit `null` for omitted nullable grid/gas/water source fields, and `_process_energy_sources` writes/overwrites a top-level `stat_rate` on battery/grid sources that have a `power_config`. The comparison drops null-valued object entries and ignores top-level `stat_rate` when `power_config` is present, so these HA normalizations do not cause drift.
- **Create/Update:** call `energy/save_prefs` with only the present fields (an empty payload when no fields are specified, which initializes HA's default four empty arrays). Create sets `external-name: default`. Update is only invoked when a managed field drifted.
- **Delete is a no-op:** it forgets the resource and leaves Home Assistant's stored energy preferences unchanged.
- **Status:** avoids echoing the full preferences: reports `preferencesHash` (SHA-256 of the canonical JSON of the observed full preferences object) and observed counts `energySourcesCount`, `deviceConsumptionCount`, `deviceConsumptionWaterCount`, `deviceConsumptionGasCount`.

## Security

- Use a long-lived access token from a dedicated **admin or owner** Home Assistant user. Home Assistant has no fine-grained scoped token for these APIs; treat the token as highly privileged.
- Store credentials, sensitive config-flow steps, options secrets, and user passwords in Kubernetes Secrets referenced by name/key only. The provider reads them at reconcile time and never writes their values to status, events, logs, or error strings.
- Flow error messages include only step IDs, field names, and HA error codes — never submitted field values. Menu choices and malformed sensitive JSON are not echoed.
- Status never contains secret values. `Integration` and `IntegrationSubentry` `status.atProvider.stepsHash` hash only public spec steps. `IntegrationOptions.status.atProvider.stepsHash` hashes public spec steps plus the referenced Secret's name/key/resourceVersion, never contents. `User` and `LongLivedToken` status record only password Secret metadata (`resourceVersion` / reference identity).
- `LongLivedToken` writes the minted token only to the connection Secret (keys `token`, `username`, `client_name`). The token is never stored in status, events, logs, or errors. The controller logs only non-secret refresh token IDs. The temporary password-login session refresh token is revoked best-effort via `/auth/revoke`.
- `InputText.status.atProvider` intentionally omits `initial`. The controller never logs or includes `initial` in status or validation errors, and the HA WebSocket client redacts the submitted `initial` value if Home Assistant echoes it in an error message. Note that `spec.forProvider.initial` is still visible in the Kubernetes API object; restrict RBAC on `InputText` resources if the value is secret.
- User-authored `Automation`, `Script`, `Scene`, and `Dashboard` configs and `EnergyPreferences` objects may contain arbitrary data (including service data with credentials or tokens). The provider sends them only to Home Assistant over REST/WebSocket, never writes them to status, events, logs, or its own error messages, and reports only non-sensitive metadata/counts/hash in status. Home Assistant's own validation error message (sanitized to a single short line by the REST client) is surfaced for troubleshooting and may describe the invalid field.
- The YAML-config, Lovelace, people, and energy APIs used by Phase 2B require an **admin or owner** Home Assistant token (some mutating commands are admin-only; `lovelace/config/save` and dashboard mutations are admin-only).
- `kubectl get` of the referenced Secrets is still governed by Kubernetes RBAC; restrict access to the provider namespace and the Secrets it reads.
- `insecure: true` disables TLS verification and should only be used for trusted in-cluster endpoints. Prefer `https` with a valid certificate.

## Home Assistant API limitations

- **Config entry inputs are write-only.** Home Assistant does not expose the data submitted to a config flow and cannot update it in place. `Integration` therefore treats `steps` / `sensitiveStepsSecretRef` as create-time inputs. A change to `spec.forProvider.steps` sets an error requiring delete and recreate; the provider never implicitly deletes data.
- **Config entries** cannot be renamed by domain; `domain` is immutable.
- **Options flows** starting with a menu are unsupported. Drift detection only covers the first form's provided fields; changes to later forms and Secret rotations are detected via the desired digest and applied on Update. Observe aborts the options flow before saving.
- **Assist pipelines:** the preferred pipeline cannot be deleted in Home Assistant. `PreferredAssistPipeline` deletion forgets the resource and leaves HA unchanged.
- **Users:** passwords are write-only in HA, so password drift outside Kubernetes cannot be observed; rotation is triggered by changing the referenced Secret's `resourceVersion`. Owner-only operations (`admin_change_username`, `admin_change_password`) fail with a clear error if the provider token is not the owner. Deleting the owner, system-generated users, or the token's own user is rejected by HA.
- **Long-lived tokens:** HA only allows a user to mint/revoke tokens for themselves via `auth/long_lived_access_token` and `auth/delete_refresh_token`. `LongLivedToken` therefore logs in as the target user with their username/password (via `/auth/login_flow` + `/auth/token`) and acts as that user over WebSocket. This requires a password login on the target user; MFA/additional login steps are unsupported. HA never returns token values, so token validity cannot be observed and `LongLivedToken` adopts by connection Secret contents rather than by external-name. Revocation on delete is best-effort and skipped (with a log message) if the password Secret/credentials are unavailable. Token identity changes (username/clientName/lifespanDays) and password Secret rotation mint a replacement token.
- **Entity/device registries:** entities and devices are integration-owned; `EntitySettings` and `DeviceSettings` never create or delete them and their delete is a no-op. New entities/devices are created by their integrations. Hidden/disabled overrides only support the `user` value that HA's WebSocket update schema allows. Computed-name alias entries (`null`) are not representable when `aliases` is managed.
- **Subentries:** only user-created subentry flows are walked; reconfigure and options flows are not implemented. Subentry flow creation does not return the new `subentry_id`, so it is discovered by diffing `config_entries/subentries/list` before/after; retry after an ambiguous response can create a duplicate. Steps are create-time inputs (digest-checked); sensitive steps are not digested.
- **Floors and labels:** names are unique in HA; duplicate-name create/update errors are surfaced. Deletion of the last floor/label leaves entities/areas/devices referencing it to HA's own cleanup semantics.
- **Storage helpers (`InputBoolean`, `InputButton`, `InputDatetime`, `InputNumber`, `InputSelect`, `InputText`, `Counter`, `Timer`, `Schedule`):**
  - IDs are server-generated by HA from the helper name (slugified, with numeric suffixes on collisions). The provider never defaults external-name to `metadata.name`; set `crossplane.io/external-name` to adopt an existing helper, and note that renaming a helper in HA does not change its ID (it remains the same stored item; the external ID is stable unless HA's UI changes it).
  - `initial` is a storage field in HA, not purely create-time: it is observed and compared for drift. HA's `input_number` storage loader drops `initial` on startup, so an `input_number` with `initial` set may be updated once after each HA restart. `InputText.initial` is redacted/omitted from status and errors.
  - HA normalizes `Timer.duration` to `"H:MM:SS"` and `Schedule` times/ranges; drift comparison is semantic (duration seconds, schedule time seconds, sorted ranges, canonical JSON `data`). Schedule `data` values must be flat JSON scalars (string/boolean/number); nested objects/arrays/null are rejected by the controller.
  - Empty/omitted optional fields reset to HA defaults on update; `counter.maximum`/`counter.minimum` clear to unbounded (`null`). Deleting a helper removes it from HA's storage collection; deletion tolerates a missing helper.
- **YAML config APIs (Automation/Script/Scene):** these endpoints write Home Assistant's `automations.yaml`, `scripts.yaml`, and `scenes.yaml` and trigger reloads. Home Assistant validates configs and rewrites legacy automation top-level keys (`trigger`/`condition`/`action`) and action `service` to the canonical keys; normalization covers those known rewrites, but future HA validation rewrites could appear as drift. Automation runtime enabled/disabled state is not managed. `configId`/`external-name` is immutable. Automation/Scene `config.id` must be omitted or equal `configId` (HA's POST handler lets a posted `id` override the URL key). Script `configId` must be a valid slug and not a reserved script object id. Home Assistant validation errors are surfaced as sanitized single-line errors; the provider never includes the submitted config object in status, logs, events, or its own error text.
- **Storage dashboards vs YAML dashboards:** `Dashboard` manages storage-mode dashboards only; YAML dashboards (mode `yaml`) are rejected and never targeted. Home Assistant requires a hyphen in `url_path` when creating storage dashboards unless `allow_single_word` is passed; the provider does not pass it, so single-word creates fail clearly (existing single-word storage dashboards can be adopted). The default `lovelace` storage dashboard is subject to HA's panel lifecycle (create is rejected because the panel exists; delete removes its config and HA re-registers the built-in panel). Omitting optional metadata fields leaves them unmanaged; omitting `config` leaves the stored dashboard config untouched. Delete relies on HA's dashboard collection listener to delete the stored config.
- **Lovelace resources:** storage resource mode only. YAML `resource_mode` is read-only and rejected (Delete is a safe no-op). Create with no external-name auto-adopts an existing exact `(url, resType)` match; a same-URL different-type conflict is refused. Resource `id` is generated by HA and immutable.
- **People:** only storage persons are manageable; YAML-defined persons are read-only. `picture` is not managed. `deviceTrackers` is the full desired set; `user_id` is cleared with null/empty. HA enforces unique linked users.
- **Label membership:** Home Assistant's update API replaces the full `labels` list, so `EntityLabel`/`DeviceLabel` do read-modify-write to preserve other labels; concurrent writers can race. HA silently filters label IDs that do not exist; the provider verifies retention and errors if the label is missing. Entities/devices are integration-owned and never created or deleted.
- **Energy preferences:** singleton with `external-name: default`. Omitted spec fields are left unchanged; explicit empty lists clear them. HA stores explicit nulls and derived `stat_rate` values for some sources; comparison normalizes those. Delete is a no-op and does not reset preferences. Validation errors are surfaced without echoing raw objects.
- **Out of scope:** YAML-only settings (`configuration.yaml`), YAML-configured helpers outside the nine storage-helper kinds above, HomeKit, Google Assistant / Alexa cloud setup, YAML-mode dashboards/resources, subentry reconfigure/options flows, Marketplace OAuth/install bootstrap, and resource kinds not listed above. Only the exact REST/WebSocket interactions documented here are implemented.
- Adoption relies on `crossplane.io/external-name`; if an adopted external object is deleted in HA, Crossplane will attempt to create a replacement (for `Integration`, missing steps then fail clearly).

## Examples

See `examples/` for manifests using placeholders and Secret references only:

- `examples/provider/credentials-secret.example.yaml` (placeholder Secret JSON), `providerconfig.yaml`, `clusterproviderconfig.yaml`, `providerconfig-filesystem.yaml`
- `examples/integration.yaml` (create and adopt), `examples/integration-options.yaml`, `examples/integration-subentry.yaml`
- `examples/assist-pipeline.yaml`, `examples/preferred-assist-pipeline.yaml`
- `examples/entity-exposure.yaml`, `examples/user.yaml`, `examples/long-lived-token.yaml`, `examples/area.yaml`
- `examples/entity-settings.yaml`, `examples/device-settings.yaml`, `examples/floor.yaml`, `examples/label.yaml`, `examples/expose-new-entities.yaml`
- `examples/input-boolean.yaml`, `examples/input-button.yaml`, `examples/input-datetime.yaml`, `examples/input-number.yaml`, `examples/input-select.yaml`, `examples/input-text.yaml`, `examples/counter.yaml`, `examples/timer.yaml`, `examples/schedule.yaml` (placeholder values only)
- Phase 2B: `examples/automation.yaml`, `examples/script.yaml`, `examples/scene.yaml`, `examples/person.yaml`, `examples/entity-label.yaml`, `examples/device-label.yaml`, `examples/dashboard.yaml`, `examples/lovelace-resource.yaml`, `examples/energy-preferences.yaml`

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
- Sensitive step merging and no-leak checks for `Integration`, `IntegrationOptions`, and `IntegrationSubentry`; partial-assistant logic and best-effort cleanup for `EntityExposure`; preferred pipeline delete no-op; `User` group mapping/password secrets/credential rotation and owner-only paths.
- Long-lived token auth flow against `httptest` REST `/auth/login_flow`, `/auth/token`, `/auth/revoke` and WebSocket `auth/long_lived_access_token`/`auth/refresh_tokens`/`auth/delete_refresh_token` mocks; connection Secret publishing via crossplane-runtime's local Secret publisher; stable observation without re-minting; secret deletion re-mint; password Secret rotation; best-effort delete revocation; no token/password leakage in status or errors.
- Entity/device registry override partial-field updates, set comparison for labels/aliases, clearing semantics, adoption/missing-entity errors, and delete no-op; floor/label CRUD + duplicate-name errors; expose-new-entities get/set/no-op delete.
- Storage-helper WebSocket client CRUD across all nine domains (`<domain>/list|create|update|delete`, `<domain>_id` update/delete keys, omitted optional fields, `null` counter bounds, missing-item delete fallback, InputText error redaction), plus per-resource Create/Observe/Update/Delete, server-generated ID external-name, adoption, drift/default comparison, validation, and schedule/timer normalization tests.
- Phase 2B: Automation/Script/Scene REST mocks (GET/404, POST payload/id handling, DELETE 400-missing confirmation), semantic config comparison + HA `trigger`/`action`/`service` rewrite normalization, adoption/immutability/errors; Person WS CRUD payloads (`person_id`, null `user_id`, empty `device_trackers`, `person/list` storage/config envelope), YAML read-only rejection; EntityLabel/DeviceLabel label add/remove preserving other labels, missing entity/device and missing-label retention errors, idempotent create/delete; Dashboard metadata/config create-update-delete, config-save partial failure retry, unmanaged field preservation, YAML dashboard rejection, hyphen validation; LovelaceResource list/create/update/delete, auto-adoption by URL+type, URL/type conflict, YAML resource_mode rejection/no-op delete; EnergyPreferences get/save subset fields, omitted vs explicit empty list semantics, HA null/derived-stat_rate normalization, counts/hash status, no-prefs and external-name handling, no-op delete.

CI (`.github/workflows/ci.yml`) is fully self-contained on GitHub-hosted `ubuntu-latest` runners: `go-ci` (gofmt check, vet, `CGO_ENABLED=1 go test -race ./...`, `CGO_ENABLED=0 go test ./...`, build) and `package-stream` validation. Package images are built and pushed to the self-hosted Harbor registry by the private `HolyBitsLLC/harvester-argo` workflow `release-public-provider.yml`, not from this public repository; no GHCR publishing is used.

## Research scope and behavioral reference

This provider was designed from a focused Phase 1 + Phase 2A + Phase 2B research scope covering Home Assistant config flows, options flows, subentry flows, Assist pipelines, entity exposure, users/auth/login flow, long-lived tokens, areas, floors, labels, entity/device registry settings, the `expose_new_entities` setting, storage-collection helpers (`input_boolean`, `input_button`, `input_datetime`, `input_number`, `input_select`, `input_text`, `counter`, `timer`, `schedule`), YAML-backed automations/scripts/scenes, persons, entity/device label membership, storage dashboards, Lovelace resources, and energy preferences:

- **Behavioral reference (MPL-2.0, reference only — no code copied):** [`toelke/terraform-provider-homeassistant`](https://github.com/toelke/terraform-provider-homeassistant), especially its scoped specs [`spec/integrations.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/integrations.md), [`spec/assist.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/assist.md), [`spec/users.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/users.md), and [`spec/registries.md`](https://github.com/toelke/terraform-provider-homeassistant/blob/main/spec/registries.md).
- **Home Assistant API behavior verified against:** [`home-assistant/core`](https://github.com/home-assistant/core) tag `2026.12.3` for Phase 1/2A (`components/auth/__init__.py`, `components/auth/login_flow.py`, `components/auth/indieauth.py`, `auth/providers/homeassistant.py`, `components/config/config_entries.py` subentry views/commands, `components/config/entity_registry.py`, `helpers/entity_registry.py`, `components/config/device_registry.py`, `helpers/device_registry.py`, `components/config/floor_registry.py`, `helpers/floor_registry.py`, `components/config/label_registry.py`, `helpers/label_registry.py`, `components/homeassistant/exposed_entities.py`, `config/config_entries.py`, `helpers/data_entry_flow.py`, `components/assist_pipeline/pipeline.py`, `components/config/area_registry.py`), and tag `2026.12.2` for Phase 2B (`components/config/automation.py`, `script.py`, `scene.py`, `view.py`, `components/person/__init__.py`, `helpers/collection.py`, `components/input_boolean/__init__.py`, `components/input_button/__init__.py`, `components/input_datetime/__init__.py`, `components/input_number/__init__.py`, `components/input_select/__init__.py`, `components/input_text/__init__.py`, `components/counter/__init__.py`, `components/timer/__init__.py`, `components/schedule/__init__.py`, `components/config/entity_registry.py`, `components/config/device_registry.py`, `components/lovelace/__init__.py`, `dashboard.py`, `websocket.py`, `resources.py`, `const.py`, `components/energy/websocket_api.py`, `components/energy/data.py`) and the [WebSocket API docs](https://developers.home-assistant.io/docs/api/websocket/).
- **Crossplane provider patterns (Apache-2.0):** `HolyBitsLLC/provider-vaultwarden` and `HolyBitsLLC/provider-hermes` (package-stream contract, SafeStart gating, ProviderConfig resolution, reconciler setup).

## License

Apache-2.0. See [LICENSE](LICENSE).
