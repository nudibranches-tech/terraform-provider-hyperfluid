## Unreleased

BREAKING CHANGES:

* resource/hyperfluid_agent: `interfaces` accepts `web` and `mail` only, and no longer reports the chat channels. `slack` and `discord` were accepted before but configured nothing; the chat channels are now managed by their own resources, and the platform ignores them in the agent's interface list. Remove them from `interfaces`.

FEATURES:

* **New Resource:** `hyperfluid_agent_matrix_channel` — the Matrix channel of an agent, Tchap included (`preset = "tchap"`): `user_id`, the bot's `password_secret_id` and `recovery_key_secret_id` (ids of plaintext `hyperfluid_secret`s, never values), `homeserver_url` (required with the generic preset), `extra_auth_hosts`, `allowed_rooms`, `allowed_users`, `auto_join`, `direct_messages`, `unencrypted_rooms` and `allow_external_inference`. With `preset = "tchap"`, `user_id` must be on a server under `tchap.gouv.fr` and `homeserver_url` is refused, both checked at plan time. A re-login is opt-in: a new `relogin_trigger` value requests one when the platform takes it (`relogin_required` true and none pending); otherwise the value is recorded with a warning and nothing is sent. A refused re-login is reported with the platform's reason, the configuration the apply changed is recorded, and the old trigger is kept so the next apply asks again. A re-login needs `secret:access` on both secrets, and its window closes after 30 minutes. Computed status: `configured`, `phase`, `identity`, `message`, `last_event_at`, `device_id`, `relogin_required` and `relogin_pending`, refreshed on read without planning changes.
* **New Resource:** `hyperfluid_agent_slack_channel` — the Slack channel of an agent (Socket Mode): `bot_token_secret_id`, `app_token_secret_id`, `team_id`, `allowed_channels`, `allowed_users`, `direct_messages`, and the same computed status.
* **New Resource:** `hyperfluid_agent_discord_channel` — the Discord channel of an agent: `bot_token_secret_id`, `allowed_guilds` (required), `allowed_channels`, `allowed_users`, `direct_messages`, and the same computed status.
* Chat channel resources: creating one sets the channel and lists its interface on the agent; destroying it removes both, and the agent stays. Every change sends the whole channel configuration again. A channel removed outside Terraform leaves the state. Imported by agent id. After a write, the apply waits (up to 5 minutes) for the state to be `settled`, so the status it records answers the configuration just written; past that, it goes on with a warning. Binding a secret needs `secret:access` on it, and a refusal names that permission.
* **New Resource:** `hyperfluid_agent_channel_limits` — the ceilings an agent applies to the web widget and the chat channels: `questions_per_hour`, `questions_per_day`, `per_sender_burst`, `per_sender_refill_seconds`, `max_question_length` (at most 4000) and `max_concurrent`, each at least 1. Destroying it resets the agent to the runtime's defaults. Imported by agent id.
* **New Data Source:** `hyperfluid_agent_slack_manifest` — the Slack app manifest for an agent, to create the app whose tokens the Slack channel references.
* resource/hyperfluid_agent: `allow_platform_tools`, to let the chat channels drive an agent whose tools include general `hfctl`; left out, it is not managed. Turning it on needs a permission on service accounts; a refusal names the one the platform reports.
* Agent writes (the agent, its widget, channels and limits) that the platform gives up on because the agent was changed by someone else at the same time are retried a few times before they are reported.
* data-source/hyperfluid_agent: `interfaces` no longer reports the chat channels, like the resource.
* resource/hyperfluid_agent_widget: changing the configuration never turns the widget back on. One disabled outside Terraform after the plan was made stays off, and the next plan enables it again.

BUG FIXES:

* resource/hyperfluid_ai_api_key: changing or removing `max_llm_rpm` or `max_llm_tpm` works again on current platforms, which no longer have the route the provider called for it.

NOTES:

* The provider now calls the API through the [Hyperfluid Go SDK](https://github.com/nudibranches-tech/hyperfluid-sdks) instead of a client generated in this repository. No configuration or state changes.
* This release needs platform 2.85.0 or later: an answer that lacks a property the current API requires is now an error. If an apply against an older platform fails while decoding the answer to a create, the object may exist without being in the state: import it or delete it before applying again.

## 0.14.0 (December 10, 2026)

FEATURES:

* **New Resource:** `hyperfluid_rabbitmq` — a managed RabbitMQ broker, with the settings of the console's broker form. `replicas` (`1`, `3` or `5`) and `storage` change in place but can only grow, and a decrease is refused at plan time; `plugins` (from the allowlist `stream`, `shovel`, `federation`, `mqtt`), `description` and `tags` change in place; `name` and `env` force a new broker. Left out, `replicas` and `storage` follow the platform defaults, including later updates to them; removing one after it was set keeps the current value; the broker image and its CPU and memory are managed by the platform. The platform generates the credentials and keeps them in the secret manager: the resource reports their names (`username_secret_name`, `password_secret_name`, `amqp_uri_secret_name`, `management_uri_secret_name`), never their values, alongside `host`, `amqp_port`, `management_port` and `phase`.
* **New Data Source:** `hyperfluid_rabbitmq` — look up an existing broker by name within an environment.

NOTES:

* The provider is now tested against Terraform 1.13 to 1.17 and OpenTofu 1.12 and 1.13.

## 0.13.1 (December 8, 2026)

BUG FIXES:

* resource/hyperfluid_secret: `plaintext` and `json` values are sent as the bare value the platform stores (a string, or the parsed JSON document) instead of a `{type, value}` envelope. The platform stored that envelope as the value itself, so a `plaintext` secret created or rotated by this provider could not be read back (a container app referencing it never started, with `Failed to read secret value … status 500`), and a `json` secret gave its consumers the envelope instead of the document. Secrets already created this way are repaired by the platform; no change to the configuration or the state is needed.

## 0.13.0 (November 30, 2026)

FEATURES:

* **New Resource:** `hyperfluid_agent_widget` — the public web widget of an agent: one `<script>` tag that puts it in a chat bubble on any site, for anonymous visitors. Creating it enables the widget, updating it sends the whole configuration again (an argument removed from the configuration is cleared), and destroying it disables it; the agent is untouched. Arguments: `allowed_origins` or an explicit `allow_any_origin`, the required https `privacy_url`, `title`, `greeting`, `colour`, `suggestions`, `lang`, `session_retention_hours` and `max_question_length`. `embed_snippet` is the tag to paste, built from the provider's `endpoint`, with the computed `widget_id`, `phase`, `script_floating_path`, `script_pinned_path`, `script_integrity` (for a tag with Subresource Integrity), `effective_max_question_length`, `warnings` and `ineligible_reason`. Rotation is opt-in: a new `rotation_trigger` value gives the widget a new id, which changes `embed_snippet`; disabling and enabling again keeps the id. The pinned script path changes on every console upgrade and is refreshed without planning a change. The platform's refusals (a capability, a tool list empty or holding general `hfctl`, a service account with write rights, a missing privacy URL) are reported in its own words, and its warnings are shown on apply. A widget disabled outside Terraform leaves the state, and the next apply enables it again. Imported by agent id. Needs the `sapience_agent_enabled` feature.

* **New Resource:** `hyperfluid_volume` — a block volume of an environment, which a virtual machine attaches as an extra disk: `name`, `size_gib`, `description`, `volume_backend` and `volume_backup`. `size_gib` grows in place where the backend supports it (the computed `expandable`) and a smaller value is refused at plan time, since the platform cannot shrink a volume and replacing it would lose its data. `volume_backend` left out is the platform's choice, read back; changing it replaces the volume. The computed `phase`, `capacity_bytes` and `attached_to` report its state. A volume a virtual machine holds cannot be destroyed: the platform's refusal is reported as such. Imported by volume id. Needs the `virtual_machines_enabled` feature.
* **New Data Source:** `hyperfluid_volume` — look up a volume by name within an environment.
* **New Resource:** `hyperfluid_sftp_account` — an SFTP login homed in a bucket of an environment, or in a directory of it: `login`, `bucket`, `prefix`, `access` (`upload_only`, `read_only` or `read_write`), `allowed_source_cidrs` and `authorized_keys`. The keys are declared as a set and reconciled: a new key is added before a removed one is revoked, and a key whose `label` changed is revoked and added again. A key keeps the text the configuration gave it, and a `label` left out stays unset although the platform shows the key's comment. `allowed_source_cidrs` left out accepts any source, an empty set accepts none, and removing it lifts the restriction; ranges the platform normalizes plan no change. Imported by `<environment id>/<account id>`. Needs the `sftp_enabled` feature.
* **New Resource:** `hyperfluid_sftp_settings` — where the organization's SFTP front is reachable from: `exposure` is `none` or `tcp_route`, applied to every storage zone. The computed `zones` report each zone's `endpoint`, `internal_endpoint`, `public_port`, `host_key_fingerprints`, `client_address` and `source_restrictions_enforceable`. Exposing waits up to three minutes for the public endpoint, and a front not published by then is a warning, not an error. An organization has one of these; destroying it sets the exposure back to `none`. Needs the `sftp_enabled` feature.
* **New Data Source:** `hyperfluid_sftp_settings` — the same settings and zones, read-only.
* **New Data Source:** `hyperfluid_image_signatures` — whether image manifest digests are signed, and by whom, as the organization's image trust sees them.
* **New Resource:** `hyperfluid_alert_matrix_bot` — a Matrix account the platform logs in to post alerts to Matrix or Tchap rooms: `name`, `preset` (`tchap`, whose homeserver follows from the MXID, or `generic` with an https `homeserver_url`), `user_id` (the MXID), `password_secret_id` and `recovery_key_secret_id` (plaintext secrets, referenced by id) and `allow_unencrypted_rooms` (default `false`). The computed `phase`, `device_id`, `message` and `relogin_required` report the bot's notifier. A bot still named by a channel cannot be destroyed: the platform's refusal is reported as such. A bot whose session ended is logged in again from the console or with `hfctl alerting matrix-bots relogin`; the provider has no action for it. Imported by bot id. Needs the `alerting_enabled` feature.
* **New Data Source:** `hyperfluid_alert_matrix_bot` — look up a Matrix alert bot by name.
* resource/hyperfluid_alert_channel: `kind = "teams_webhook"`, a Microsoft Teams Workflows webhook, with the same write-only `url` and `url_wo_version` rotation as the Slack and Discord kinds. The URL must be on `*.logic.azure.com` or `*.environment.api.powerplatform.com`.
* resource/hyperfluid_alert_channel: `kind = "matrix"` with `matrix = { bot_id, room }`, required for that kind and refused for the others (as are `url` and `recipients` on a Matrix channel). `room` is a room id (`!…`) or an alias (`#…:server`); the platform resolves an alias and stores the id, reported in the computed `matrix.room_id`. `room` keeps the configured value, so an alias never plans a change against the resolved id: on read it is kept while the bot is unchanged and it still names the stored room (as its alias or its id), and otherwise (import, or a channel repointed outside Terraform) it reads as the stored alias, else the room id.
* data-source/hyperfluid_alert_channel: `matrix` (`bot_id`, `bot_name`, `room_id`, `room_label`) for a Matrix channel, and the `teams_webhook` and `matrix` kinds.

* resource/hyperfluid_container_app, resource/hyperfluid_key_value_cache, resource/hyperfluid_managed_postgresql, resource/hyperfluid_virtual_machine: `port_forward` turns port forwarding on, so that principals holding the resource's `port_forward` permission can open `hfctl port-forward` tunnels to it. It defaults to `false`, and an opt-in left off is never written into the resource. The platform refuses `true` while its administrator keeps the matching security rule off; the computed `port_forward_allowed` reports that rule. A resource whose port forwarding was turned on outside Terraform plans to turn it off until the configuration sets `port_forward = true`.
* resource/hyperfluid_container_app, resource/hyperfluid_compute_dock, resource/hyperfluid_virtual_machine: `volume_backup = { enabled, backup_target_id }` chooses whether the volumes (the app's volumes, the dock's shared `/home`, the machine's root disk) are backed up and which `hyperfluid_backup_target` receives the restore points. Left out, the platform's choice is kept and read back, so the organization's `volume_backups_required` rule never plans a change; removing the block does not turn backups off (set `enabled = false`). Removing `backup_target_id` moves the restore points back to the platform's placement.
* resource/hyperfluid_virtual_machine: `root_disk_volume_backend` picks the volume backend of the root disk. Changing it replaces the virtual machine. No read reports it, so an import does not recover it and the first apply after one adopts the configured value.
* data-source/hyperfluid_container_app, data-source/hyperfluid_key_value_cache, data-source/hyperfluid_managed_postgresql, data-source/hyperfluid_virtual_machine: `port_forward` and `port_forward_allowed`.
* data-source/hyperfluid_container_app, data-source/hyperfluid_compute_dock, data-source/hyperfluid_virtual_machine: `volume_backup`.

* resource/hyperfluid_container_app: `ports = []` declares an app that listens on no port: no other application or internet visitor can reach it, it gets no default health probe, and `port` reads as null. Left out, a new app listens on the deprecated `port` if set, else on no port (it used to get 8080), and an existing app keeps its ports. Exposing an app with no port is refused at plan time, and so is a `health_check_path` without `health_check_port` on one.
* resource/hyperfluid_service_link: a `ContainerApp` target that listens on no port is refused before the link is created, instead of the apply waiting on a link the platform can never open. Such an app can still be a link's `consumer`.

BUG FIXES:

* resource/hyperfluid_container_app: a change to `ports` that moves or removes the primary port no longer fails the apply with "Provider produced inconsistent result": the computed `port` is planned from state only while `ports` is unchanged.
* resource/hyperfluid_container_app: a port whose `protocol` is left to its `HTTP` default is created as an `HTTP` port. It was sent with no protocol, which the platform stores as raw `TCP`, so the apply failed with "Provider produced inconsistent result" and the port got no public route.

## 0.12.0 (November 12, 2026)

BREAKING CHANGES:

* resource/hyperfluid_managed_postgresql: `engine = "timescaledb"` is no longer accepted. It never enabled TimescaleDB.

FEATURES:

* **New Resource:** `hyperfluid_open_data_pipeline` — an open data pipeline, the one the console's Open Data page creates: an opendata connector (`connector_slug`, with its `params` as a JSON object) that loads its source into the Iceberg table `schema_name`.`table_name` of a data container (`data_container_id`), full refresh on every run. It is created through the open data ingestion endpoint and then read, updated and deleted as an ordinary pipeline. `params` is compared as JSON, so key order and whitespace plan no change. `connector_slug` is checked against the connector catalogue at plan time, whenever a pipeline would be created with it: an unknown slug fails the plan with the available ones named, since the platform itself only notices at the first run. A catalogue that cannot be read fails the plan too. `suspended` and `max_duration_minutes` change in place; any other change replaces the pipeline. A `schedule` left out at creation runs the pipeline once (`one_off`), and left out afterwards keeps the pipeline's schedule. `name` must be a DNS-1123 subdomain, the form the platform stores it in. `max_duration_minutes` is not recovered by import, and the next in-place update after an import sends it as null, which hands a budget set in the console back to the schedule. Imported by pipeline id, like `hyperfluid_pipeline`: the connector, its params and the destination are recovered from the pipeline's detail, so a configuration that does not match plans a replacement, and a pipeline that is not an open data connector pipeline is refused.

* resource/hyperfluid_managed_postgresql: `extensions`, to enable PostgreSQL extensions (`postgis`, `postgres_fdw`, `pg_stat_statements`, `vector`…), each with an optional `version` and `ensure = "absent"` to drop it. Removing an entry does not uninstall the extension. The computed `extension_status` reports the state of each extension. `engine` can be left out: it defaults to the one the extensions need (`postgis` for the PostGIS extensions), or the source's on a `restore`.

BUG FIXES:

* resource/hyperfluid_managed_postgresql: removing `pitr.archive_interval_seconds` now resets the database to the platform's interval instead of keeping the last value.
* resource/hyperfluid_pipeline: a `schedule` left out of the configuration no longer replaces the pipeline when something else changes (`suspended`, `max_duration_minutes`, or the first apply after an import). The framework marks such a schedule unknown before the plan modifiers run, and the replacement check ran before the prior value was restored.

## 0.11.0 (October 28, 2026)

DEPRECATIONS:

* data-source/hyperfluid_env: deprecated in favour of `hyperfluid_environment`, which takes the same arguments. Renaming `data "hyperfluid_env"` to `data "hyperfluid_environment"` plans no change, and `hyperfluid_env` keeps working.

FEATURES:

* **New Resource:** `hyperfluid_environment` — create an environment (`name`, `slug`), imported by its slug. Both force a new environment. Destroying an environment deletes everything in it, so `deletion_protection` (default `true`, Terraform-only) refuses both a destroy and a replacement until it is set to `false` and applied. Creating one needs the `harbor:create` permission and room in the organization's environment quota; the provider names whichever is missing.
* **New Data Source:** `hyperfluid_environment` — look up an environment by slug or name, to get the id other resources take as `env`.
* **New Resource:** `hyperfluid_s3_access_key` — a long-lived S3 key of an environment for an existing service account (`service_account_id`, referenced through the `hyperfluid_service_account` data source). The secret is returned once and stored, sensitive, in state. Revoking a key also revokes the older keys of the same service account, which is reported as a warning. Scoped keys, which the console issues together with a dedicated service account, are created in the console: Terraform never creates service accounts.
* **New Resource:** `hyperfluid_role` — a custom role and its `permissions` (keys such as `secret:read`). The system roles `owner`, `editor` and `viewer` cannot be created, changed or imported.
* **New Resource:** `hyperfluid_group` — a group with its `members`, `roles` and `grants`. Destroying it deletes the group.
* **New Resource:** `hyperfluid_service_account_access` — the `roles`, `grants` and `attributes` of a service account created in the console or with `hfctl`.
* **New Resource:** `hyperfluid_user_access` — the `roles` and `grants` of a user, including the organization-wide roles given at sign-up or by invitation. Removing the last owner is refused.
* IAM lists (`permissions`, `members`, `roles`, `grants`, `attributes`) are sets. A list left out of the configuration is not managed; once set, it is authoritative, and removing it clears it. Destroying an access resource clears the lists it manages and keeps the principal. A role or grant anchored with `resource_uuid` or `resource_type` needs an exact `scope_path`, and unknown permission keys fail the plan. Import ids are the role, group, service account or user id, and no list is managed after import until the configuration sets it.
* **New Data Source:** `hyperfluid_permissions` — the permission catalog, optionally narrowed to one `resource_type`.
* **New Data Source:** `hyperfluid_group` — look up a group by name, with its `members`.
* **New Data Source:** `hyperfluid_service_account` — look up a service account by `client_id` or display `name`; its secret is never returned.
* **New Data Source:** `hyperfluid_role` — look up a role by name, system roles included, with the permission keys it holds.
* **New Data Source:** `hyperfluid_user` — look up a member of the organization by `email` (case-insensitive), with their organization-wide `roles`, to feed `hyperfluid_user_access.user_id` or a group's `members`. The user must already have accepted an invitation to the organization. Needs the `user:read` permission.
* resource/hyperfluid_container_app: `env_vars` (an ordered list of `{ name, value, secret }`, each variable set from exactly one of a plain `value` and `secret`, the name of an organization-wide `hyperfluid_secret` whose value never lands in state; a value can reference an earlier plain variable as `$(NAME)`, and a reference to a secret-backed one is refused at plan time since those are set after every plain variable), `image_pull_secrets`, `command`, `args` and `init_containers` (at most 4; each runs the app's own image unless it sets `image_repository` and `image_tag`, and inherits the app's environment and volumes unless `inherit_env` or `mount_persistence` is false). A list left out of the configuration is not managed: it reports what the app has and an update never sends it, so an init container provisioned by an app template survives an apply. Once applied, removing a list from the configuration clears it; `[]` clears it explicitly. Init container names, image pairs, blank executables, duplicate variables and private secret references (under `users/`) are refused at plan time. Plain `env_vars` values are stored in the app's spec and in state: put credentials in a secret.
* resource/hyperfluid_container_app: a non-empty `command` or `args`, on the app or on an init container, needs the organization's container command override feature; the platform refuses it otherwise, and the provider reports that by name. An app keeps updating after the feature is turned off: an unchanged main command is never re-sent, and the platform accepts an init container that keeps its name, command and args. Clearing a command is always allowed.
* resource/hyperfluid_container_app: `file_mounts` (inline `content` or an organization-wide `secret_name`; 8 KiB per file, 32 KiB in all), `custom_domains` (`fqdn`, `tls_mode`, `tls_secret_name`) with the computed `custom_domain_statuses`, `autoscaling` (conflicts with `replicas`; scaling to zero or on HTTP concurrency needs `expose_to_internet` and an HTTP port), `metrics` (`port` names an entry of `ports`), `custom_resources` (an explicit `cpu_millis` / `memory_mib`, conflicting with `resource_tier`) and `resource_mode`. `file_mounts`, `custom_domains`, `autoscaling` and `metrics` follow the same rule as the lists above: left out they are not managed, and once applied, removing one clears it (`autoscaling` and `metrics` through `clear_autoscaling` / `clear_metrics`). The computed `image_digest` and `tag_is_floating` report the pinned digest and whether the tag can be re-pushed upstream. Terraform now waits for an autoscaled app to converge on the count its autoscaler chose.
* data-source/hyperfluid_container_app: `env_vars`, `image_pull_secrets`, `command`, `args`, `init_containers`, `file_mounts`, `custom_domains`, `custom_domain_statuses`, `autoscaling`, `metrics`, `resource_mode`, `image_digest` and `tag_is_floating`.
* **New Resource:** `hyperfluid_alert_channel` — a notification channel alerts are delivered through: `email` with its `recipients`, or a Slack or Discord webhook. The webhook `url` is write-only and sensitive, since the platform only returns it masked (`url_masked`); rotate it with `url_wo_version`.
* **New Resource:** `hyperfluid_alert_rule` — an alert on one Monitoring panel of one resource, with a warning and/or a critical tier, a `comparator` and a hold time (`for_seconds`).
* **New Resource:** `hyperfluid_alert_threshold` — the organization's override of a capacity signal's thresholds (`pvc_disk`, `bucket_quota`). Destroying it resets the signal to the platform defaults; a signal reset outside Terraform drops from state. Its import id is the signal.
* **New Data Source:** `hyperfluid_alert_channel` — look up an alert channel by name.
* Alerting needs the organization's `alerting_enabled` feature; without it the provider reports the feature by name.
* **New Resource:** `hyperfluid_sql_engine_cluster` — a SQL engine cluster (Trino) in an environment: `worker_replicas`, the coordinator and worker sizes, the query limits, `worker_auto_scaling`, `description` and `refresh_interval`, all changed in place. A tuning attribute left out is never sent, so the platform keeps resolving its default. `expose_to_internet` is only managed when set. Imported by id.
* **New Data Source:** `hyperfluid_sql_engine_cluster` — look up a SQL engine cluster by name within an environment.
* **New Resource:** `hyperfluid_sql_engine_catalog` — a catalog of a SQL engine cluster, one resource for every `kind`: `iceberg` (with `bucket_name`), `postgresql` (with exactly one of `managed_postgresql_user_id` and `connection_secret`), `mysql`, `mariadb` and `clickhouse` (with `connection_secret`), and the `tpch`, `tpcds` and `faker` demo datasets. A credential source that does not fit the kind is refused at plan time. Catalogs cannot change in place. Imported as `<cluster_id>/<name>`; the credential source is not recovered, and the first apply records it from the configuration.
* **New Resource:** `hyperfluid_pipeline` — a data pipeline declared as the body `hfctl pipelines create --spec` takes: `type` and a `spec` JSON object, while the resource owns the `pipeline` block (`name`, `env`, `schedule`). `harbor_bucket` references default to `env`. `suspended` and `max_duration_minutes` change in place; any other change replaces the pipeline. Runs stay out of Terraform. Imported by id; `type`, `spec` and `max_duration_minutes` are not recovered, and the first apply records them from the configuration.
* **New Resource:** `hyperfluid_nextflow` — the Nextflow deployment of an environment: `buckets`, `egress`, `config`, `runtime_image`, `head`, `task_quota`, `storage` and `scm`. Settings left out are resolved by the platform. Runs are launched with `hfctl`. Needs the `nextflow_enabled` feature.
* **New Resource:** `hyperfluid_compute_dock` — a Slurm cluster in an environment, with its `partitions`, `/home` volume, login and REST nodes, and `auto_suspend_idle_minutes`. Partitions, `enabled`, `version`, `home_size` and auto-suspend change in place. Needs the `compute_docks_enabled` feature.
* **New Resource:** `hyperfluid_agent` — a Sapience AI agent: its `inference`, prompts, `tools`, `data_sources`, `service_account_id`, `interfaces`, `mail` and `desired_state`. A capability is an agent with a `speciality` and a `subagent_of`. Needs the `sapience_agent_enabled` feature.
* **New Data Source:** `hyperfluid_nextflow`, `hyperfluid_compute_dock` and `hyperfluid_agent` — look one up by name within an environment.
* **New Resource:** `hyperfluid_virtual_machine` — a virtual machine in an environment, booted from a catalog image (`image_source_ref`, `image_key`) with its `cpu`, `memory`, `disk` and an optional cloud-init `user_data_secret_name`. `running`, `description` and `tags` change in place, and `install_media_removed` detaches an installer's media once the guest is installed; any other change replaces the machine. Terraform waits for `Running` (or `Stopped`). Imported by id. Needs the `virtual_machines_enabled` feature.
* **New Resource:** `hyperfluid_virtual_machine_user` — a guest OS account with a generated password, an SSH public key read from a `hyperfluid_secret` (`ssh_public_key_secret_name`), or both. No credential lands in state. Terraform waits for the guest agent to connect and apply it. Every change replaces the account. Imported as `<vm_id>/<user_id>`.
* **New Data Source:** `hyperfluid_virtual_machine` — look up a virtual machine by name within an environment.
* **New Data Source:** `hyperfluid_virtual_machine_images` — the images an environment can boot, to pick `image_source_ref` and `image_key` from.
* When the organization does not have the feature a resource needs, the error names it.

ENHANCEMENTS:

* resource/hyperfluid_ai_api_key: `max_llm_rpm` and `max_llm_tpm`, applied in place; removing one clears it. `platform_max_llm_rpm/_tpm` and `effective_max_llm_rpm/_tpm` report the platform's cap and what the gateway enforces.
* data-source/hyperfluid_ai_api_key: the same six ceilings.
* resource/hyperfluid_managed_postgresql: `backup_placement = "platform"` leaves the backup target to the platform; it conflicts with `backup_target_id` and applies in place. No view reports it, so it is carried from state.
* resource/hyperfluid_backup_target: `bucket_name` backs up into a bucket of the environment, and the external endpoint attributes are then computed from what the platform resolved. Switching between the two replaces the target.
* resource/hyperfluid_key_value_cache, data-source/hyperfluid_key_value_cache: `resources` (`requests`/`limits` `cpu`/`memory`); removing it clears them.

BUG FIXES:

* resource/hyperfluid_container_app: removing `health_check_path` removes the app's health check. The update used to leave it in place, so the apply ended in an inconsistent result. `health_check_port` now requires `health_check_path`, since the platform ignores a port alone.

## 0.10.0 (October 20, 2026)

DEPRECATIONS:

* resource/hyperfluid_container_app, data-source/hyperfluid_container_app: `name` is deprecated in favour of `slug`; it is the same value. Renaming `name` to `slug` in a configuration plans no change, and `name` keeps reporting the slug for references that read it.

FEATURES:

* resource/hyperfluid_container_app: `image_source { git { ... } }` deploys the image a Git repository declares in `hyperfluid.toml`, instead of a literal `image_repository` / `image_tag` (the blocks conflict). `provider`, `repository` and `credential` are required; `base_url`, `branch` or `tag_pattern`, `path`, `container`, `interval` and `alert_on_sync_failure` are optional, and an omitted one is never written into the app, so the platform's defaults can change underneath it. `credential` names a `scm_credential` secret and is required even for a public repository: unauthenticated provider API calls are rate-limited per source IP, which every app of the cluster shares, while a token gets its own budget. What the platform resolved is reported by the computed `resolved_image`, `resolved_ref`, `revision`, `last_synced_at` and `sync_error`, which Terraform never plans a change for: a release made through Git is not drift. `image_repository` and `image_tag` are no longer required when `image_source` is set. Removing the block detaches the source and applies the literal image.
* resource/hyperfluid_container_app: `image_source.git.sync_policy` is `auto` (every change found in Git rolls out) or `manual` (a change is only reported until someone runs Sync in the console or `hfctl apps sync`; the first image of a new source still rolls out). Omitted, it is never written into the app and the platform treats it as `auto`, or as `manual` while the organization has automatic sync turned off, in which case an explicit `auto` is refused. Check now and Sync are actions and have no Terraform equivalent.
* data-source/hyperfluid_container_app: `image_source` (with `git.sync_policy`), `resolved_image`, `resolved_ref`, `revision`, `last_synced_at` and `sync_error`; `image_repository` and `image_tag` report the resolved image of a Git-sourced app, or null before its first check.
* resource/hyperfluid_secret: `secret_type = "scm_credential"` creates a Git credential, with a write-only `value` of `{ provider, username?, base_url?, token }` rotated through `value_wo_version` like any other secret. `provider` is `github`, `gitlab` or `forgejo`.

ENHANCEMENTS:

* resource/hyperfluid_container_app: `slug` sets the app's identifier, and is derived from `display_name` when omitted. `display_name` (the app's name, shown in the console and not unique), `description` and `tags` are new and change in place.
* data-source/hyperfluid_container_app: looks an app up by `slug`, and reports `display_name`, `description` and `tags`.
* The `hyperfluid_airflow` and `hyperfluid_airflow_connection` descriptions call a harbor a Hyperfluid environment, as the product does, and errors from every resource read `invalid environment` and `list environments` instead of naming a harbor.

BUG FIXES:

* resource/hyperfluid_container_app, data-source/hyperfluid_container_app: apps are resolved by slug, their only unique key, instead of by display name. Since display names may repeat within an environment, matching one could bind a resource after create, or a data source lookup, to another app. `name` is the app's slug and the data source's `name` now only matches a slug.

## 0.9.0 (September 22, 2026)

FEATURES:

* **New Resource:** `hyperfluid_airflow` — a managed Apache Airflow 3 environment, with its metadata PostgreSQL cluster, DAG bucket, task-pod egress grants and `airflow.cfg` overrides.
* **New Resource:** `hyperfluid_airflow_connection` — a managed Airflow connection to a PostgreSQL cluster, a bucket, or a catalog on a Trino Data Dock; the platform puts the credential in place and rotates it, so none ever reaches Terraform state. A Trino connection names `trino_ref` plus a required `catalog` — the session default for unqualified table names, not a scope — and task pods reach the dock at its in-cluster address; it carries the environment's own service account, so `permission_level` does not apply to it and is refused at plan time.
* **New Data Source:** `hyperfluid_airflow` — look up an existing Airflow environment by name within a harbor.
* **New Data Source:** `hyperfluid_airflow_connection` — look up a managed connection by the `conn_id` a DAG asks for.

ENHANCEMENTS:

* resource/hyperfluid_managed_postgresql: point-in-time recovery — `pitr` opts a database in and pins how tight its recovery point objective is, `restore` bootstraps a new database from a backup or from another database's continuous archive at a chosen moment (paired with `restore_wo_version`, which makes a changed restore visible to Terraform), and `archive_interval_seconds`, `first_recoverability_point`, `last_successful_backup_time` and `last_failed_backup_time` report the window a restore can target
* data-source/hyperfluid_managed_postgresql: the same four recovery-window attributes
* resource/hyperfluid_backup_target: `retention_days` sets how long base backups and WAL archives are kept, applied in place
* data-source/hyperfluid_backup_target: `retention_days`
* `hyperfluid_service_link` accepts `Airflow` and `Pipeline` as a `consumer` kind, and refuses both as a `target` kind at plan time — matching the API, which treats each as consumer-only because both reach their targets and neither is ever reached.

BUG FIXES:

* resource/hyperfluid_managed_postgresql: a cluster created with `backup_target_id` no longer fails the apply with an inconsistent-result error — the id is carried through a read, which no API view reports
* `make fetch-spec` no longer vendors an empty spec. The console spec passed 1 MiB (~2.1 MB), above which GitHub's contents API inlines no base64 and answers `"content": ""`; `base64 -d` of nothing succeeds, so the fetch wrote a zero-byte file and exited 0. It now streams the blob with the raw media type and refuses any result that carries no `openapi` version or no paths, so a failed fetch is a red build rather than a silently emptied client.
