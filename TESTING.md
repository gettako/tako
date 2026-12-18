# Manual testing checklist

Live verification log for Tako on a real two-node cluster (master + external
worker). Each entry records what was exercised against running servers, not
just unit tests. Update the date and result when an area is retested; a pass
older than the code it covered is a claim, not evidence.

Status key: ✅ pass · ❌ fail (issue linked) · ⚠️ partial · ⬜ not tested yet

Last full pass: 2026-12-18, cluster on `dev+73097d7`, Traefik v3.8.3.

## Deploy sources

- ✅ Deploy from GitHub via the connected GitHub App, including the repo
  picker listing synced repositories (2026-12-18, #56)
- ✅ Clone a private repository with a short-lived installation token; token
  absent from logs (2026-12-18)
- ✅ Deploy from a Dockerfile / public git URL
- ✅ Deploy a prebuilt image
- ✅ Deploy a Compose stack, including multi-container stacks with a database
- ⬜ Pull an image from a private registry with stored credentials
- ✅ Cancel a running build and queued deployments (#31)
- ✅ Watch paths and tag triggers are stored and validated (#30);
  ⬜ watch-path filtering proven against a real webhook push

## Auto-deploy

- ✅ On push: deployment starts automatically, live in ~36s (2026-12-18)
- ✅ On tag: push without a tag does not deploy; pushing a matching tag
  deploys in ~37s (2026-12-18)
- ❌ Fresh GitHub Apps were born with a webhook URL that 404s, so
  auto-deploy never fired until the URL was corrected by hand (#81, fixed
  in code, needs a fresh-app retest)
- ❌ After a tag deploy the service branch field is overwritten with the tag
  name, which then breaks push matching (#85)

## Domains and ingress

- ✅ Domain with automatic HTTPS via Let's Encrypt
- ✅ Compose service domains target a chosen container and port; two domains
  on one stack can point at different containers (2026-12-18, #41)
- ✅ Unknown compose target and target on a non-Compose service are rejected
- ❌ Custom SSL: the certificate type was stored but never used; no upload
  path existed (#80, field removed)
- ✅ Worker joins a host whose 80/443 are taken, via `--no-traefik`;
  preflight failure message suggests the flag; `--enable-traefik` on a
  worker that already has Traefik is a safe no-op (2026-12-18, #42)
- ⬜ Full cutover `--no-traefik` → `--enable-traefik` on a live host
- ⚠️ Domain behaviour on a node without Traefik: badge and warning exist;
  honest routed status, sslip.io/Visit handling, and API rejection are
  still to land
- ✅ Fleet RAM total is reported correctly across nodes (#43)

## Deployments

- ✅ Manual rollback to a previous deployment, ~10s, no non-200 responses
  observed during the swap; roll-forward likewise (2026-12-18)
- ⬜ Automatic rollback when a new deployment fails its health check
- ✅ Agent restarted mid-build: deployment is reconciled to failed with an
  honest log line instead of hanging until timeout (2026-12-18)
- ✅ Drain before update and graceful shutdown
- ✅ Terminal and exec into Compose services by short service name,
  including custom `container_name` (2026-12-18, #49)
- ✅ Environment variables and secrets reach the container, masked in API
- ⚠️ Raw `.env` editor works, but `export KEY=value` lines are not
  supported (#85)
- ✅ Cron jobs run on schedule; failing commands record exit codes
- ⬜ Replicas > 1: traffic spread and one replica killed

## Resource limits

- ✅ CPU/RAM limits are applied to the container and survive redeploy
- ✅ CPU limit enforced under load: 0.25 core held at ~25% of one core
  across repeated samples (2026-12-18)
- ✅ Memory limit enforced: allocation past 128 MB is OOM-killed, no swap
  escape (2026-12-18)
- ❌ OOM kills are invisible in Tako; service metrics look stale (#86)

## Nodes and updates

- ✅ Worker enrollment over mTLS with one-time token and CA fingerprint
  pinning; external worker verified (2026-12-17)
- ✅ Commit-based build identity on master and agents; update check against
  the upstream branch
- ✅ One-click OTA update of a two-node cluster, worker before master,
  snapshot first, Traefik not restarted (2026-12-18)
- ✅ Incoming commit titles shown before updating (code landed; first live
  sighting on the next update)
- ❌ Login sessions did not survive a server restart or OTA (#78, fixed in
  code, needs a restart retest)
- ⬜ Manual rollback of an OTA cluster update
- ⬜ Uninstall / unenroll a worker on a disposable host
- ⬜ Move a service from one node to another (planned pain point for v1;
  stateless services only)

## Backup and restore

- ✅ Cluster snapshot to S3-compatible storage (R2) with checksum
- ✅ Snapshot restore: state returns, login and settings intact
- ✅ Per-service volume backup and restore (#33)
- ✅ Host reboot: agent, Traefik, and services recover on their own
- ✅ External backup (restic) restore proven against a real snapshot,
  database integrity check clean (2026-12-18)

## Accounts and security

- ✅ Invite tokens are single-use; member role is refused admin settings
- ✅ Audit log records deploys, snapshots, restores, setting changes
- ⬜ TOTP two-factor login end to end with a real code
- ⬜ Passkey login with a real authenticator
- ❌ GitHub App private key and webhook secret stored plaintext in
  `cluster_settings` (#84)
- ❌ Creating a service with a nonexistent node is accepted (#85)

## Console

- ✅ Mobile layout with bottom tab bar (desktop verified; phone viewport
  checked by hand)
- ✅ No hardcoded status cards: DNS instructions and master-daemon cards
  removed, replaced with one honest DNS hint (#50)
- ✅ GitHub App connect return flow reports success with account and repo
  count (#53)

## Installer and first run

- ✅ Fresh install on a clean host; master agent enrolls over mTLS
  automatically during install (2026-12-17)
- ✅ Existing stateful services migrated in as Tako services with bind
  mounts to their previous data, data intact after cutover (2026-12-17)
- ⚠️ Non-interactive install needs the public/private IP environment set,
  otherwise it prompts on a tty and fails headless
- ✅ Console reachable over HTTPS with a certificate issued for its domain

## Service types and storage

- ✅ Image service with a persistent volume and bind mount; data survives
  redeploy
- ✅ Multi-port publishing, including UDP and TLS ports alongside HTTP
- ❌ One host port already in use silently cancelled all port mappings
  (#37, fixed in code, needs a retest)
- ⚠️ Database services (Postgres, MySQL, Redis, Mongo) create containers
  and volumes; early builds failed them with an HTTP health probe against
  the database port (#10)
- ✅ Compose stack with database, queue worker, and scheduler containers
  running as one service
- ✅ Deleting a service removes its containers and routes; foreign
  containers with a matching slug are left alone (#1)
- ✅ Redeploy keeps the service healthy and the domain answering

## Observability

- ✅ Container logs readable from the console and API
- ✅ Service metrics returned (freshness questioned in #86)
- ✅ Deployment history with status transitions queued → building →
  deploying → live, and honest failure states
- ⚠️ Cancelled deployment history disappears when the service is deleted
- ✅ Node list shows online state, ingress status, and per-node resources

## Notifications and integrations

- ⚠️ Notification channel configuration is stored; a test send to a real
  Discord/Telegram webhook has not been proven end to end
- ✅ GitHub App installation syncs repositories across personal and
  organization accounts
- ✅ Repository picker in the create-service dialog lists the synced
  repositories per account (#56)
- ⬜ GitLab, Bitbucket, or Gitea providers (not implemented)

## Validation and honesty checks

- ❌ Negative or absurd CPU/RAM limits were accepted without validation,
  silently meaning unlimited (#15)
- ❌ Invalid cron schedules were accepted as active and then never ran,
  with no error (#16)
- ✅ Trigger type and tag pattern are validated; invalid values rejected
- ✅ Unknown compose domain target rejected with a clear error
- ✅ No hardcoded status anywhere it was checked: version identity,
  ingress badge, and update availability all come from real state; the
  cards that did not were removed (#50)
