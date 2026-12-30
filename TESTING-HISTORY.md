# Live test history

What was tested on running servers, newest first, and below it the checklist per
area. What is not tested yet is in [TESTING.md](TESTING.md); a "not tested" in an
entry here was true on its date.

Status key: ✅ pass · ❌ fail (issue linked) · ⚠️ partial · ⬜ not tested yet ·
🙋 needs a human with a real device or account

Latest pass: 2026-12-30, remaining checks on the same two disposable Onidel
VMs at `nightly+bc69e57`, API and direct HTTP; the console was not clicked
in a browser. Production was not touched, and the VMs were left running.

- ⚠️ Published ports warning (#541): the stored Compose service still
  reported `openPorts: [18081]`, its domain and the published port both
  answered 200, and the warning text ("Anyone can reach this service
  without ...") is present in the running console bundle. Clicking the
  warning in a browser remains open.
- ✅ Strict XSS (#574): on the whoami service in block mode with the Strict
  profile, plain XSS payloads were rejected with 403 in query, path,
  User-Agent, Referer, cookie and POST body (OWASP rules 941100-941390 in
  the events), while the baseline answered 200. The XSS part of the Strict
  wording now has a live sample; encoded variants passing earlier stand as
  recorded.
- ✅ Node diagnostics, stopped container and offline (#413): with the
  worker Traefik stopped, the report listed it as exited and degraded.
  With the worker agent stopped and the node offline, the report answered
  at once, said the agent was not connected with its last heartbeat, and
  marked the rest not measured. The agent was restarted and the node came
  back online.

Previous pass: 2026-12-30, PR #570, #572 and #577 on two disposable Onidel
VMs (master 2 vCPU/4 GB, worker 1 vCPU/2 GB, New York) clean-installed at
`nightly+bc69e57`. Production was not touched. API and direct HTTP checks;
the console was not clicked in a browser.

- ⚠️ Published ports (#570/#541): a stored Compose service with an explicit
  domain target reported `openPorts: [18081]`, its domain answered 200 and
  the published port answered 200 directly from the internet. A Git-only
  Compose service (`docker/awesome-compose`, `prometheus-grafana/compose.yaml`)
  reported `openPorts: [9090]` and answered directly on 9090; its stack ended
  in error only because the sample Grafana also publishes 3000, which the
  console already holds on loopback. Clicking the warnings in a browser, an
  automatic target, and a reverse-proxy shared-address warning remain open.
- ✅ CA rotation (#572/#545): with the worker stopped and offline, rotation
  staged a new CA, the master renewed, early retirement was refused with
  409, the worker reconnected with the new CA, retirement succeeded, the
  current fingerprint changed, both nodes stayed online and a service
  answered 200 afterwards.
- ⚠️ Fugu profile wording (#577/#574): the new Standard/Strict descriptions
  are in the running console bundle. On a disposable whoami service Standard
  blocked `/.env` (403) and passed ordinary SQLi and XSS (200); Strict
  blocked `/.env` and SQLi (403) while three encoded XSS samples still
  passed (200), so the XSS part of the Strict wording is not yet proven by
  a live sample.

Previous pass: 2026-12-29, everything since v0.7.0 on the five-node production
cluster at `nightly+5a942a9`, after merging #568 (squash), #569 and #571
(rebase) and updating over the air from `nightly+7279488`. Disposable `lt-`
services only; production settings were restored and the 23 production services
ended as they began (20 healthy, 2 not deployed, 1 stopped).

- ✅ Node rename and back, YAML validation with line numbers, diagnostics of a
  healthy node without secrets, Compose volumes with sizes, a deployment
  refused by Deploy limits and then deployed, and a `docker_compose` service
  with a stored Compose file. (#400, #481, #413, #358, #412, #551)
- ✅ Fugu: retention set from the console, forgetting one address, a manual
  ban lifted and held over a Fugu restart, check times, a rule skipped for
  one field only, and published ports reported in `openPorts`.
  (#548, #525, #547, #531, #527, #541)
- ⚠️ Fugu health levels read `running` with its since time; stopping CrowdSec
  was not induced because a production service is fail-closed. (#532)
- ✅ Signed webhook alert to a real receiver, heartbeat every minute, editing
  a worker `traefik.yml` with invalid YAML refused, Restart Traefik, the
  reason of a refused certificate and Try again, and the per-table schema
  running on the master. (#542, #393, #543)
- ⚠️ Turning the Traefik access log off for the whole cluster was not done:
  it would create an admin choice that cannot be undone exactly and restart
  Traefik on five production nodes twice. (#393)
- ✅ Restoring a database backup into the same service and into a new copy,
  and a six-hour maintenance preview link on an HTTPS domain: visitors 503,
  cookie 200, revoked 503. (#546, #557)
- ⚠️ An encrypted cluster snapshot was created, wrong keys were refused, and
  the archive decrypted outside with the right key. Restoring it over the
  production cluster was not done. (#544)
- ✅ Docs only: the strict-mode note and the v1 compatibility policy.
  (#555, #539)

Previous pass: 2026-12-29, #399 on the production cluster, by the operator in a
real browser at the operator's request.

- ✅ The old GitHub App was disconnected in the console and connecting again
  created a new app, `tako-69324`.
- ✅ Installing it on gettako, then SIOPENHSS, STAIMuhajirin, octopyid and
  getpoka, redirected back to the console every time, with no GitHub 500.
- ✅ The end state matched the state before disconnecting: 5 organisations,
  89 repositories synced, and the "GitHub App installed" banner shown.

Previous partial pass: 2026-12-28, the per-table schema before its release, on a copy of
the database of the local cluster's master (schema 35, 32 tables, 38,885 rows), on the host.
The master itself was not touched and the copy was deleted afterwards.

- ✅ `Migrate` ran the old migrations 36 to 41, recorded 42 to 77 without running them, and
  left goose at 77.
- ✅ Every table kept its number of rows, and the schema is the same as a new database's.
- ⬜ The new server on a running cluster, and an update to it through the console.

Previous partial pass: 2026-12-28, #393 before its release, on the local
three-node cluster in Incus. The master and `tako-worker-1` ran the server, console
and agent of the branch, built on the host and loaded as images; `tako-worker-2`
kept the agent of v0.6.5. Afterwards the database of the master, the images, the
compose files and every `traefik.yml` were put back as they were.

- ✅ The new server and agents changed nothing: `traefik.yml` and the start time of
  Traefik stayed the same on all three nodes.
- ✅ `traefik.yml` of a worker saved through the API: written in place (same
  inode), seen by the Traefik container at once, no temporary file left.
- ✅ Restart Traefik on the worker: answered in 5.3 seconds, port `80` answered again.
- ✅ A key Traefik does not know (`notATraefikSetting: true`) does not stop it.
- ✅ `checkNewVersion: maybe` stops it. The restart answered 502 with
  `strconv.ParseBool: parsing "maybe": invalid syntax`, and the sites of the
  node were down until the file was fixed through the API and Traefik restarted.
  The first try reported a Traefik that came back as down, because Docker sets the
  restart count back to 0 on a restart; the check compares the start time since.
- ✅ Access log off: the worker, then the master, each restarted about 5 seconds
  apart, in 12.8 seconds for the request. Only the two lines of `accessLog`
  left the files, and a request to the worker was no longer logged. The worker
  with v0.6.5 answered "too old to change traefik.yml" and kept its file.
- ✅ Access log on with the worker's agent stopped: the worker was reported
  offline, and got `accessLog` and a Traefik restart 5 seconds after its agent
  connected again.
- ⬜ The console: the setting in Settings, the notice on the Live page, and the
  warning and Restart Traefik in the editor were not clicked on the cluster.
- ⬜ A worker updated over the air to this agent; the agent was swapped as an image.

Previous partial pass: 2026-12-28, #523 and #533 before their release, on a
disposable virtual machine with Ubuntu 24.04, 2 vCPU and 4 GB, installed with
`install.sh`. All requests were test requests from one fixed address on the
machine next to it. First with `b3793af`, then with the fixes. CrowdSec was
v1.8.3.

Eight saves in 24 seconds, Standard and Strict in turn, while `/.env` was
requested all the time. Both profiles have to answer 403:

|                             | `b3793af`                         | with the fixes    |
| --------------------------- | --------------------------------- | ----------------- |
| Passed unchecked            | 2,479 of 6,165, over 32.3 seconds | 0 of 7,552        |
| `engine_unavailable` events | 64                                | 0                 |
| Settled after the last save | 44 seconds                        | 22 and 61 seconds |

- ✅ Eight full switches between the profiles with a busy CPU: 0 of 28,296
  attacks passed. One took about 32 seconds to Standard and 62 to Strict. An
  earlier run let 2 of 15,884 through, sent while the old CrowdSec closed.
  Fugu asks again since gettako/fugu `7da8359`
- ✅ A new CrowdSec has the newest rules before it takes over. The first try
  did not, because the agent looked for a container with another name
- ✅ A ban ends with Fugu. After 30-minute bans, ordinary requests of the same
  address got 403 until Fugu stopped, 12 seconds after the uninstallation
  began with the data kept and 23 with everything deleted, and then 200. No
  container and no route was left
- ✅ The ban did not come back with a new installation. An attack was blocked
  again at once, because the settings of the service were kept
- ✅ The block page is not cached: `Cache-Control: no-store`, and Chromium got
  the service with the same address, Back and reload. A tab that stayed open
  still showed the old page
- ❌ With `b3793af`, an uninstallation whose request was dropped after
  4 seconds brought Fugu back: the service blocked again after 26 seconds
  (#533)
- ✅ With the fix, the same uninstallation finished on its own
- ✅ The API lists the banned address with the time its ban ends, also after a
  change of the profile, and none after uninstalling

Previous partial pass: 2026-12-28, `nightly+d7a69ce` on the five-node
production cluster, 24 services.

- ✅ An image without a shell deploys with the console defaults (#510, PR #515)
- ✅ The rate limit of a service (#514)
- ⚠️ The pages for visitors (#512): partial pass
- ⚠️ The usage figures of Fugu soon after it started (#513): partial pass
- ⬜ Not tested: the full address of an attack and Inspect (#509)
- ✅ The Tako Pro page in the console: the trial is a 30-day email request,
  Activate is disabled with a note that this version cannot activate a
  licence yet, and there is no active trial or Pro status (#508)
- ✅ A worker joining a fresh master (#511), on two disposable hourly
  servers, `nightly+aa76f4b`: with the agent port closed the worker stopped
  and named the command to run on the master; after
  `install.sh --expose-grpc` on the installed master the same join
  succeeded and the worker came Online

Previous partial pass: 2026-12-27, Fugu on two real servers with
`nightly+2169abc`: a master with 2 vCPU and 4 GB, and a worker with 1 vCPU
and 2 GB. Each node built Fugu from its source. CrowdSec was v1.8.3.

- ✅ Standard and Strict, Monitor and Block, and a skipped rule
- ✅ Failing open and failing closed, with CrowdSec and with Fugu stopped
- ✅ A restart of the servers, and an update over the air
- ✅ A ban
- ✅ Uninstalling with the data kept, and with everything deleted
- ✅ The console, and HTTPS with a certificate from Let's Encrypt
- ✅ Real scanners from the internet attacked the test domain. All of the
  attacks that were seen were blocked
- ⚠️ The node page said "Unknown" for the CPU and memory of Fugu, while
  CrowdSec had figures. The console looked again only after 30 seconds, and
  Fugu starts last. Fixed after this test
- ⚠️ A new domain got its certificate only after Traefik was restarted, about
  10 minutes later. Seen once, cause unknown
- ⬜ Not tested: the full address of an attack, Inspect and the new pages for
  visitors, which came after this build

Previous partial pass: 2026-12-26, the fixes of #493, #496, #498 and #499
after their merge, on the five-node production cluster updated over the air
from `nightly+a772448` to `nightly+4243513`. A snapshot was taken first, all
five nodes came back online on the new build, and the service count was the
same before and after. One disposable Compose service on the master, deleted
afterwards with its data folder; the counts returned to the baseline.

- ✅ A stored compose file with a repository that has no compose file in it
  was used as the fallback, and `build: .` built the repository Dockerfile
  and went live (#499)
- ✅ `./data` was bound from the agent data folder on the host, inside the
  checkout, and a marker written by the container was there on the host.
  There was no `/tmp/tako-compose` (#493)
- ✅ A deployment with a missing env file failed before touching the running
  container, automatic rollback ran, and the service stayed Running, not
  error (#498)
- ✅ A service log line with terminal colors was shown as plain text in the
  console; the raw container log held the escape codes (#496)
- ✅ A menu/filter select in the console has the visible border of a card
- ⬜ Not tested: moving data that already sits in `/tmp`, a large folder,
  restart persistence, existing `./` data moving into the checkout, going
  back when a moved stack does not start, a Git app whose build fails, and
  the log of a build that prints colors. The agent had no buildx, so the
  classic builder ignored `dockerfile_inline` and built the repository
  Dockerfile instead of the inline one

Previous partial pass: 2026-12-26, the fixes of #498 and #499 before their
release, on the local three-node cluster in Incus. The server and the agent of
one worker came from the branches. Not a production cluster.

- ❌ With the v0.6.5 agent, a missing env file took a running service to error
  (#498), and `build: .` in a stored compose file did not build (#499)
- ✅ With the fix, the same failure left the service healthy, with automatic
  rollback on and off. The log did not mention a health check
- ✅ A deployment that replaced the container and then crashed showed error
- ✅ The new server with a v0.6.5 agent behaved as before
- ✅ A stack with a stored compose file moved its data into the checkout with its
  owner and mode, built from the repository, mounted a file from it and had its
  variables. A second deploy moved nothing, and the data was on the node after a
  restart of the server
- ⬜ Not tested: an app that is not Compose, a stack on the master, and going
  back when a moved stack does not start

Previous partial pass: 2026-12-26, the fix of #493 before its release, on a
worker of the local three-node cluster in Incus (Ubuntu 24.04). The agent of
the worker came from the branch, the rest was v0.6.5. Not a production
cluster.

- ❌ With the v0.6.5 agent, what a Compose service wrote to `./data` was gone
  after a restart of the server (#493)
- ✅ With the fix, the first deploy of a pasted stack and of one from Git moved
  that data with its owner and mode, and the services were healthy
- ✅ A file from the repository was mounted, and `env_file: .env` had the
  variables of the service. The image that was built did not contain them
- ✅ A push with a missing env file failed with a message that says what to do.
  The automatic rollback to a version with `env_file: .env` ended healthy
- ✅ The data was still there after a new agent container and after a restart of
  the server, and stayed on the node after the services were deleted
- ⬜ Not tested: a stack on the master, a large folder, and the update itself
  through the console
- ⚠️ Found on the way: a deployment that fails before it starts anything marks
  the running service as error (#498)

Previous partial pass: 2026-12-26, the fix of #489 before its release, on the
local three-node cluster in Incus. The console and the installer came from the
branch, the agents were v0.6.5. Not a production cluster.

- ✅ A worker that lost its enrollment was brought back with **Enroll again** in
  the console: the same node, its service healthy, and a new deployment live.
  The dialog showed the node as online again by itself (#489)
- ✅ The command for a worker, run on the master, was refused and changed
  nothing there (#489)
- ✅ A worker went from `--no-traefik` to `--enable-traefik` with two apps that
  ran behind another Traefik, one routed by labels and one by a file. Both
  answered through Tako's Traefik 13 seconds after the old one stopped
- ⚠️ In a first try the containers joined `tako-network` while the old Traefik
  still ran: it lost the route set by labels. The guide has the other order
- ⬜ Only plain HTTP: no certificate was requested or moved

Previous partial pass: 2026-12-26, v0.6.5 on a local three-node cluster in
Incus, updated from a source install of 2026-12-16 that predates agent
certificates. Not a production cluster; checked through the API and on
the nodes, not in a browser.

- ✅ The database went from migration 3 to 35, the integrity check passed,
  the project and its service stayed, and the service kept running. The
  agent of the master enrolled by itself
- ❌ Both workers stopped at "CA fingerprint missing", as the guide says
  they do. Enrolling them again the way the guide describes was refused by
  the port check, and with Traefik stopped it created a new node; the
  service of the old node kept running but could not be deployed or moved
  (#489). With a token bound to the node through the API and
  `--skip-port-check` the worker came back as itself, its service healthy
- ✅ A worker renewed its certificate by itself. For this it was given one
  that was 80 of its 90 days old, signed by the CA of the cluster (#438)
- ✅ The same worker restarted with the certificate from before that renewal,
  as if the answer was lost: accepted, renewed again, and the older one
  stopped being accepted as previous after the next restart (#438)
- ✅ A cluster restore from a snapshot taken before the renewal: the worker
  stayed online, also after its agent restarted, and a new deployment was
  accepted (#462)
- ✅ The avatar and the uploaded service icon, both deleted after the
  snapshot, were back after the restore (#463)
- ✅ A Traefik file with broken YAML for a worker was refused 400 naming
  the line, and was not on the node; a valid one was written, read back and
  deleted (#480, #255)
- ✅ The agent of a worker was killed during a deployment and started again
  after about 50 seconds: the deployment ended failed, the previous
  container kept running, and the service was healthy again

Previous partial pass: 2026-12-26, the v0.6.5 release on a fresh
disposable single-node cluster, installed with the release
`install.sh --version v0.6.5` on a clean Ubuntu 26.04 host with no
Docker: Docker Engine 29.10.2 was installed, all four containers
came up on the v0.6.5 images (`stable+5827fac`), the console and
`/health` answered, and `.env` and `docker-compose.yml` are mode
600 with the secrets only as `${...}` references in the compose
file (#439). The server image alone refuses to start with no
`TAKO_AUTH_SECRET` and with a known example secret, both exit 1
naming the fix (#418), and with a secret but no
`TAKO_INITIAL_ADMIN_PASSWORD` it stops after migrations naming
that variable instead of creating a default-password admin (#440).
Console in a real browser against this cluster, light and dark at
1440, 390 and 768 px: dashboard, projects, nodes, deployments,
settings, profile, monitor, live and a service page all rendered
with no horizontal overflow and no page errors; the setup card,
the bottom bar on the phone, the settings section list and the
Update Tako dialog (whole cluster and Traefik tabs) fit the phone
width (#406, #479, #483, #485, #486, #487). Disposable `lt-`
project, image service with a named volume, users and cron.
Cluster snapshot and restore: a snapshot taken with the service
healthy, then a project and a user created and the pre-snapshot
user deleted; restoring brought the snapshot state back (the
later project and user gone, the deleted user back), the admin
signed in again, the node stayed online on `stable+5827fac` and
the volume marker was intact (#436, #437, #462, #463 in part:
single master node, so a worker renewing its certificate after
the snapshot and avatar/icon tables were not exercised; the
health-history endpoint answered after the restore). An archive
whose database was changed and repacked was refused 500 naming
the checksum mismatch, with nothing restored, and a corrupted
archive was likewise refused (#437). A snapshot taken after an
enrollment token was issued holds no enrollment tokens (#436).
With the backup directory made immutable, a manual snapshot
failed and a channel switch stopped with 502 `snapshot_failed`
saying nothing was changed; no update run started and the node
stayed on stable (#445, through the same snapshot gate an OTA
update uses; the cluster was already on the latest release, so
no OTA itself was started). Traefik: the version endpoint
reported current and pinned; after the node was put on Traefik
v3.8.2 by hand, the upgrade endpoint brought it back to the
pinned v3.8.3 and the console kept answering (#478). Saving a
Traefik file with broken YAML was refused 400 naming the line
and the file did not exist afterwards; a valid file saved, read
back and deleted (#480, master only). A cron writing to the
service volume every minute succeeded, then with the agent
stopped across one scheduled minute that run was recorded
`failed` with "node ... is not connected to the master" and no
line reached the file; the next run after the agent returned
succeeded (#468). A lost certificate renewal was simulated by
recording a new serial with the agent's current serial as
previous: the restarted agent registered and stayed online with
its old certificate (#438, master agent; a real worker renewal
was not forced). Not exercised: creating and installing a real
GitHub App and removing it from one of several accounts (#399,
#447), which needs a GitHub account or organization of its own.

Previous partial pass: 2026-12-26, the audit follow-up fixes (#465,
#466, #467, #469; PRs #476, #477) live on the whole cluster, updated
by OTA from `nightly+ab886bd` to `nightly+78e8efa` (code `48e6870`)
after a manual snapshot; all five nodes online on the new build,
production count unchanged at 21, key domains answering. Disposable
`lt-` project, services, volumes, images, backup and user on the
leader, removed afterwards. A cron writing the time to its own volume
every minute kept running through the OTA; every recorded success had
its matching line in the file, and no run fell in a disconnect, so
the failed-while-disconnected half stays untested (#468). During a
restore of a 1.2 GB volume, start, stop and restart were each refused
409 naming the restore, twice: once running, once stopped; afterwards
the checksums matched the backup, restart worked again, and the
stopped service stayed stopped (#466). Two public repositories
without a Dockerfile deployed and answered: Node built
`FROM node:26.15.1-alpine3.25`, Go built
`FROM golang:1.27.5-alpine3.25` onto `alpine:3.25.1`, and the volume
backup above ran on the moved helper image (#469). A disposable
account signed in twice; changing its email with the password kept
the first session and signed the second out (#465). Every worker's
`/opt/tako/docker-compose.yml` is mode 600 after the OTA (#467).

Previous partial pass: 2026-12-26, the member-role and account fixes
(#458 to #465, #467; PRs #471, #473, #475) and the cluster-restore
fix (#462, #463; PR #474) on the whole cluster, updated by OTA from
`nightly+a5eec00` to `nightly+ab886bd` after a manual snapshot
(`snap-1798250238249`, then the OTA's own `snap-1798250250099`); all
five nodes online on the new build, production count unchanged at
21, key domains answering as before. Disposable `lt-` project,
services, volume, registry, cron and users on the leader, removed
afterwards, the volume included. As a member: mounting another
service's named volume, a `tako-data-` volume, or patching an own
service onto the other volume was refused 403 naming the volume,
while an own volume created and deployed healthy (#461); a
`file://` repository was refused 400 on create and on patch and
stored nothing, while an https repository created (#458, not
deployed); adding a registry and deleting a disposable one were
refused 403, the production registry list untouched (#459);
running, rescheduling and deleting the cron of a host-access
service were refused 403, and the same cron through another
service's URL answered 404 for read, run, patch and delete, the
cron intact afterwards (#460). Creating a user with a public
default password was refused 400, and a disposable account whose
stored hash was set to that password (simulating an old account)
was refused sign-in with 403 naming the reset command (#464).
Changing the disposable member's email without the password was
refused 400, with a wrong one 403, and with the right one it
changed (#465). The master's `/opt/tako/docker-compose.yml` went
from 644 before the OTA to 600 after it (#467). Not exercised
live, by design on production: restoring a cluster snapshot
(#462, #463); those rest on the merged code, the PR regression
tests (`TestRestoreKeepsTheNodesOfThisCluster`,
`TestRestoreBringsBackEveryTable`) and green CI.

Previous partial pass: 2026-12-26, the second audit wave (#414, #426 to
#429, #436 to #449; PRs #451 to #457) live on the whole cluster,
updated by OTA from `nightly+1f39e13` to `nightly+a5eec00` after a
manual snapshot; all five nodes online on the new build, production
count unchanged at 21, key domains answering. Disposable `lt-`
project, service, volume, users, invite and files on the leader,
removed afterwards. The Traefik editor on the master now reads the
disk: a custom file changed on the node read back with its new content
through the API, repeating yesterday's failure (#426). During a
disposable redeploy the events stream sent `services` and `changed`,
the recent deployments then showed the new deployment live at the top
and the queue answered empty (#427, #428). The access log streamed
`snapshot` then `requests`; a unique visitor request and a console
request both arrived, the console entries carry the console host the
internal filter hides, and no access-log polling path appeared (#414).
A stored profile time zone survived a save that omitted it, and the
deployed profile chunks hold no time zone setting (#429). Creating a
user without a password was refused 400 and `password123` did not sign
the disposable member in (#440). Two-factor setup and passkey options
without or with a wrong password were refused 400/403 and answered
200 with the correct one (#441). A member deleting a basic-auth
domain, or the whole service, was refused 403 (#443). An invite for
an existing account was refused 409 and did not change its password;
re-addressed to a new account it worked once and reuse was refused
400 (#444). A member terminal ticket was refused 403; an admin
terminal closed about 1.9s after its session logged out, with
`open_terminal` and `close_terminal` in the audit log (#449). A volume
backup restored its marker after the marker changed, a deploy started
during the restore queued behind it and went live after, and the
service stayed healthy (#442). A volume backup naming a removed
explicit S3 bucket failed 502 instead of falling back (#446). Not
exercised live, by design on production: cluster snapshot restore
(#436, #437), certificate renewal loss (#438), a fresh installer
(#439), an update whose snapshot fails (#445; this OTA did snapshot
first), a GitHub App uninstall (#447) and enrolling as master (#448);
those are judged from the merged code and PR tests, CI green.

Previous partial pass: 2026-12-26, the audit fixes of #416 to #426
(PRs #430, #431, #433, #434, #432, #450) live on the whole cluster,
first on `nightly+e2e7d62`, then updated by OTA to `nightly+1f39e13`
after a manual snapshot; all five nodes online on each build,
production count unchanged at 21, key domains answering. Disposable
`lt-` services on the leader, removed afterwards with their project,
the member user, the test session and the test files. As a member: a
bind mount `/:/host` and a Compose stack refused 403, an ordinary
image service deployed healthy, changing the image or env of an
admin's bind-mount service refused 403 (#416); a forged
`_TAKO_PATH_ROUTES` env was stored but the victim domain kept serving
the victim (nginx) and the attacker only its own domain (httpd), so
#435 stays closed. `?token=` answered 401 while header and cookie
answered 200; a terminal ticket opened one socket, `echo` answered,
the same ticket again answered 401, a member asking for a ticket got
403, and the Traefik access log held no session token (#417). A Git
deploy went healthy and a volume backup restored its marker after the
file was deleted (#419). Maintenance on a disposable domain answered
503 and stayed maintenance through restart, stop and start, then
ending it served the site again (#420); verifying the console domain
showed the real issuer and expiry, and a domain without a certificate
was not called active (#421); service metrics answered for `15m` and
400 for `1h`, `6h`, `24h`, `7d` and an unknown range (#422); a backup
with an unknown plan id answered 404 (#423). A domain path with a
line break, carriage return or backslash was refused 400 while a
plain path was accepted; a cross-site form post with the session
cookie got 403 and the same-site post succeeded; a 6 MB login got
413; an unsigned GitHub webhook got 401; a CORS preflight from
localhost got no `Access-Control-Allow-Origin` (#418, four of six
gaps; two-factor replay and the public-secret start refusal were not
exercised live). Audit search found entries older than the latest 200
of 1,204, offset paging worked, an unknown category got 400 (#424).
Deployment lists filtered by service or status returned 10 rows
without logs, and limit/offset paging worked (#425). The Traefik
editor failed on the master: a custom dynamic file changed on the
node still read back with its old content through the API, because
custom files of the master are served from the database copy, so
Refresh cannot show the change and the save-over-newer check compares
against the stale copy; #426 reopened with that evidence.

Previous partial pass: 2026-12-25, the redeploy fixes of #408 (PR #409)
live on the whole cluster on `nightly+5e9c185`, updated by OTA from
`nightly+cfff9c7` after a manual snapshot of the leader data; all five
nodes online on the new build, production count unchanged at 21.
Disposable service on the leader node (health check path, a file locked
exclusively in the mount, high TCP and UDP host ports): with a writable
bind mount the redeploy succeeded twice and a 0.3 s `docker ps` watcher
never saw two containers of the service running at once (219 samples
with one, 3 with none during the swap); a broken image failed its
health check, auto-rollback brought the previous container back with
its TCP and UDP host ports published and answering, mount data intact.
The same passed with a named volume, and a service without a mount but
with host ports also got its ports back after a broken deploy and
rollback. The disposable high ports are not in the cloud firewall
allowlist, so they were probed through the host loopback and the
published bindings. Only then was the original DNS service of the
issue redeployed, after a backup of its data: the old container
stopped first, the new one came up healthy with 53 tcp/udp and 853 tcp
published, DNS answered from outside over UDP and TCP, the TLS port
answered with a valid certificate, and the console status returned to
healthy from `error`. Disposable service, project, containers, volume,
images and files removed after; the inventory matches the start except
the cluster version and the recovered service. Not induced live: a
rollback that itself fails, auto-rollback switched off, and a previous
snapshot missing fields (the snapshot fallback is covered by the PR
regression tests). Before that, 2026-12-25, `node_metrics` retention remeasured on
the leader about 24 hours after PR #398 (#375), read-only. 66,789 rows
at 19:38:50 UTC against 54,141 at the first measurement on 2026-12-24
(and 513,292 before retention): the rise is the fifth node, which joined
after that first measurement and already holds 8,477 rows, plus the two
nodes from 2026-12-21 still filling their 7-day window (12,085 and
11,967 rows). The two nodes with a full window sit at 17,130 rows each,
the cap of about 7,200 raw samples for 6 hours plus one row a minute
for the rest of the 7 days, plus the fringe younger than the hourly
cleanup. Per node about 7,194 samples are younger than 6 hours; older
than 7 hours there is at most one row per node per minute; the only rows
past their tier are the minutes that crossed 6 hours, and 20 rows that
crossed 7 days, since the cleanup at the 19:28 UTC server start, which
the next hourly run removes. The database file is unchanged at
88,748,032 bytes, `page_count` unchanged at 21,667, and
`freelist_count` fell from 16,487 to 15,649 as new rows reused free
pages. No `retention cleanup node_metrics error` in the `tako-server`
log since that start; the previous container's log is gone, so the full
24 hours of log could not be checked. Bounded: with five nodes the
table plateaus near 85,000 rows and the file does not grow while free
pages remain. Before that, 2026-12-24 (PR #404, `edca12a`, on the cluster;
CI green on main, manual snapshot `snap-1798116555312` first, then the
whole cluster updated by OTA from `50a2bb3`, run `ota-1798116567489`
succeeded 12:52 UTC with all five nodes online on `nightly+edca12a`,
production count unchanged at 21 (19 healthy, 2 not deployed) and
two production domains answering 200 before and
after. Pass, API side (#399): the connected GitHub App still showed
five installations and 133 synced repositories in the picker data. The
data behind the older-app note in Settings → Git is correct: every
`git_providers` entry served by `/api/v1/settings` now carries
`appSlug`, `appSettingsUrl` pointing at the connected app's settings
page on GitHub under its owner organization, and `setupOnUpdate:
false` for this app that predates the manifest fix, so the note shows
with the right link; the Setup URL the note displays is built from
the console origin. The manifest endpoint now returns `setup_url`
plus `setup_on_update: true` for the production HTTPS origin, for a
public plain-HTTP origin (before this change both fields were absent
there) and for localhost; no manifest was submitted to GitHub. Not
tested: a real GitHub App create, install and configure/update
returning to the console, which needs a test account or organization;
#399 stays open until that is proven. The console note itself
passed a browser check the same evening (20:53 WITA, footer
`nightly+edca12a`): Settings → Git Providers shows the older-app
note naming Post installation → Redirect on update with the
production Setup URL, its "Open app settings" link points at the
connected app's settings page under its owner organization, a
Dismiss button is present, and all five connected accounts show as
Connected; nothing was dismissed or changed.
Before that, 2026-12-24 (PR #403,
`50a2bb3`, on the cluster;
all five nodes online on `nightly+50a2bb3`, CI green), disposable
`lt-pr403` project, repository Compose stack, domains and repository
removed after with the production count unchanged at 21 (19 healthy,
2 not deployed) and the checked production domains answering 200
before and after. Pass (#401): a Compose stack whose compose file
exists only in its repository (no stored `composeFile`), with an
`app` service listening on 8000 declared through compose `expose`
(the image exposes no such port) and a sidecar, no manual network
alias, deployed healthy on the leader; the API reported
`composeServices` as app:[8000], sidecar:[]. A domain with no chosen
target and a domain with target service `app` port 8000, both added
before the deploy, answered HTTP 200 with the app container's marker;
two more domains added after the deploy, with and without a chosen
target, also answered 200 with the same marker, and only the app
container was attached to `tako-network`. Container logs and exec
accepted the stack service names `app` and `sidecar`. Pass (#402,
API side; the console card is checked separately in a browser): the
queue worker that recycles itself hourly was watched through a full
recycle at 12:58:52 WITA (04:58:52 UTC); before it the service was
healthy with health `running` and restart count 161, exit code 0, and
at the first poll after, and again over three minutes later, it was
still healthy/`running` with count 162 and exit code 0, never
`restarting` or failing. Health history recorded the brief restart
with its real times (restarting 04:58:52.913Z, running
04:58:52.984Z) and 24h uptime stayed 99.99%; jobs ran normally after
the recycle. No regression (#399): the GitHub App still showed five
connected installations and 134 synced repositories in the picker
data; installing on a new organization was not retested, as that
needs a fresh org. Before that, 2026-12-24 (PR #398, `082584e`, on the cluster),
whole cluster updated by OTA from `9f7574d` after a manual snapshot
(`snap-1798051688809`), disposable `lt-pr398` project, services,
volumes, DNS record and repository removed after with the production
count unchanged at 20. Pass: only the two services that had never
deployed (`test-placeholder`, `lihat-placeholder`) became
`not_deployed`; every other production service kept its status, node
and leader container ID, and production domains answered as before
(one production domain was 500 before and after). A new Application
service was `not_deployed` in the API list and detail, with no
container, no deployment and only the placeholder page on its domain;
start, stop and restart answered 409. A push before the first deploy
reached the GitHub webhook (200) and created no deployment or
container; the delivery body in GitHub was not read. Changing the
node, setting App Port 18080, an env var and a domain all saved while
still undeployed. The first explicit deploy ran on the newly chosen
node, answered through the domain with the env var, and the next push
auto-deployed; changing the node afterwards answered 409. Image and
Compose (public URL) services likewise created undeployed and then
deployed live. Cancelling a first deploy returned the service to
`not_deployed` and its node could still be changed. MongoDB kept
`tako-data-lt-pr398-mongo` at `/data/db` and the same anonymous volume
at `/data/configdb` across two redeploys, with a marker document and a
marker file intact and one container running (#395); PostgreSQL kept
its named volume and marker row across two redeploys. `node_metrics`
fell from 513,540 rows to 53,043 as the new server started, with no
retention error in the log; afterwards each node held about 7,190
samples younger than 6 hours, at most one row per minute older than
7 hours, and nothing older than 7 days. The database file stayed
88,748,032 bytes while free pages rose from 0 to about 16,500. Graph
data for node and cluster at 15m, 1h, 6h, 24h and 7d had no holes
(largest gap 104 s, in the 7d cluster series). The browser pass
followed the same morning (2026-12-24, done by 03:07 WITA): the New
Service menu offers only Application, Container Image and Docker
Compose (no Database, as known); each modal asks only for source,
name and node, with Cancel and Create Service and no deploy button;
Compose sources are GitHub and Public URL only, no Template. The
Not Deployed card and detail show Deploy / Deploy Now only, no
Start, Stop or Restart, and the App Port field is visible under
Networking & Ports. Light and dark matched. Cluster and node charts
rendered without holes at 15m, 1h, 6h and 24h; neither page offers
a 7d range in the console, so the 7d series is only verified through
the graph API. Not tested: the modal and Not Deployed screens at
phone width (no viewport emulation in the browser used), a service
originally created from a Compose template (none could be
identified), the GitHub delivery body, and the 24-hour `node_metrics`
size, which is still to be measured. With #396 and #397 deployed
(02:51 WITA) and live-tested, the 14-day v1.0 clock starts
2026-12-24 03:07 WITA. Before that, 2026-12-23 (fixes for #387, #388 and #390 on the
cluster), disposable `lt-` project and database services on the aarch64
leader after a cluster snapshot, removed after with the production count
unchanged at 20. The cluster was on `nightly+c880e93` when the snapshot
was taken and updated to `nightly+9f7574d` before the deploys ran; both
contain the fix. Pass: PostgreSQL without a version deployed 19.0 with
its volume at `/var/lib/postgresql`, PostgreSQL 18.7 likewise and 17.12
at the legacy `/var/lib/postgresql/data`, each keeping a marker row
across two redeploys with one container; changing the 17 service to
`postgres:19` failed as `failed_rolled_back` with the container's own
reason in the log (existing data, `pg_upgrade` needed) and rolled back
to 17 with the marker. `pgvector/pgvector:pg17` and
`timescale/timescaledb:latest-pg17` as type `postgresql` got
`tako-data-<slug>` volumes, passed the `pg_isready` probe and kept
their markers across two redeploys; the vector extension installed.
KeyDB (`eqalpha/keydb:latest`, type `redis`; `keydb/keydb` does not
exist in the registry) got its volume at `/data` and stayed healthy
although the image has only `keydb-cli`, so the probe fell back to the
port; its marker survived two redeploys. `mariadb` and `cassandra`
without an image answered 400 naming the supported types, and
`mariadb:11` with its own env and port 3306 deployed healthy through
`mariadb-admin`, keeping its marker across two redeploys. One-click
MySQL 26.10.0, Redis 8.12.2 and MongoDB 9.0.9 without a version all
deployed healthy and kept their markers across two redeploys. Every
connection string shown connected as written from the host (loopback)
and from a container on `tako-network` (stable name), each database
tested while it was the only one of its kind on the node; for MySQL and
MariaDB the client took the address and credentials from the string,
as it does not read the URI itself. Manual backups of the no-version
PostgreSQL and of pgvector restored into empty containers with their
markers. New issue: a redeploy discards anonymous volumes beside the
named data volume (MongoDB's `/data/configdb` was a fresh volume after
each redeploy, #395). Not tested: data in an anonymous volume from an
older agent (every node already ran an agent newer than the fix, so
there was no old node to start from) and Percona (its image is
amd64-only and the leader is aarch64). The password in the generated
KeyDB connection string is not enforced by that image, which ignores
`REDIS_PASSWORD`; `redis-cli` still connects. Before that, 2026-12-23
(fixes for #387, #388 and #390), not on the cluster: server and agent
built from PR #391 in a throwaway Ubuntu
24.04 container, master only, services first deployed on `179b680` and
then updated. Pass: TimescaleDB 17 with a row in its anonymous volume
kept it across two redeploys; the PostgreSQL service without a version
that failed before deployed 19.0 and kept its data across a redeploy;
pgvector 17 deployed, got `tako-data-vec` and kept its data across a
redeploy; PostgreSQL 17 kept its volume path and data, and changing it
to 19 failed with the reason in the log and rolled back to 17 with the
data; `mariadb` without an image answered 400, and with `mariadb:11` it
deployed healthy. Not tested: these on the cluster, PostgreSQL 18,
KeyDB, Percona. Before that, 2026-12-23 (fixes for #381, #382 and #383
on the cluster), whole cluster updated by OTA to `f295aa5` after a snapshot,
disposable project and services on the leader, removed after with the
production count unchanged at 19. Pass: a PostgreSQL 17 backup plan
with cron `* * * * *` ran without a trigger, set `lastBackupAt`, and
its dump restored with the marker row; a copy uploaded to a disposable
S3 endpoint and was listed in the bucket, and when the endpoint was
stopped the scheduled run recorded the upload error and the backup
alert reached a webhook ("It was taken, but the upload to S3 failed");
an archive engineered three days old (row, local file and S3 object)
was pruned from disk and bucket by a one-day retention while the newest
stayed; a wrong database name failed with the pg_dump reason, sent the
alert, and fixing it sent the recovery; restarting the server container
between schedules still ran the next backup; MySQL, MariaDB (Compose),
Redis and MongoDB dumps all restored with their markers. A repository
whose Dockerfile copies `sub/demo/README.md` built and served the
submodule file, a missing submodule failed the Clone step naming its
URL, a private submodule of the same owner deployed through the GitHub
App with the token masked in the log, and a Compose service with a
submodule deployed twice. Every connection string shown for
PostgreSQL 17, MySQL, Redis and MongoDB connected as written from the
host and from another container; the second PostgreSQL on the node
showed no `127.0.0.1` address; database ports were closed from outside;
a published database showed the public address and bound `0.0.0.0`
(connecting from the internet timed out at the cloud firewall);
redeploy kept the data with one container, and a deploy with a missing
image rolled back to a live container with the data. Confirmed still
failing: PostgreSQL with no version (`postgres:latest`, unhealthy,
#387) and `pgvector/pgvector:pg17` (TCP probe, unhealthy, no
`tako-data-<slug>` volume, #388). New issue: `databaseType: "mariadb"`
is accepted at creation but cannot deploy (#390). Footprint numbers
are on #375. Not tested: host reboot with the new agent (no disposable
host), Valkey separately from Redis, a submodule the GitHub App cannot
read beyond the missing-repository case. Before that, 2026-12-23
(fixes for #381, #382 and #383 in a throwaway container), then
2026-12-23 (disposable-service live tests),
leader on `nightly+29b845e`. Pass: fresh git deploy with the slim
agent, Dockerfile in a subdirectory (`app/Dockerfile`, build context
repo root) live and answering HTTP 200; watch paths both ways — a
push touching `app/**` auto-deployed to live, a push touching only
`other/` recorded a `skipped` deployment naming the watch paths;
cancelling a queued deployment ended it `cancelled` with the live
release untouched; manual database backup of a disposable Postgres
saved locally with dump and checksum, and a dump of a nonexistent
database failed honestly (502, plan status `failed`). Fail, issues
opened: git submodules are not initialised on clone, so builds
copying submodule files fail (#381); database backup plans never
run on their cron schedule, retention never prunes, and backup
alerts ignore them (#382); a database connection string points at
the node public IP while the port only binds loopback (#383).
Disposable project, services and backup archive removed after;
production service count unchanged. Before that, 2026-12-23
(benchmark follow-ups), leader node
running the slim images from PR #379 (agent without the Docker CLI,
standalone `docker-compose` v2.27.0 answering inside the agent,
console without npm or sharp, Node v22.24.0; compressed image sizes
about 34 MB agent and 61 MB console). Bare-IP HTTP on the leader
answers 404 from Traefik and the console answers on loopback, as
PR #378 intends; the installer output itself was not re-run on a
fresh host. The idle benchmark page from PR #376 is live at
docs.gettako.dev/benchmark with the measured numbers and caveats.
Notifications form retested live with a dummy Discord webhook:
direct-open of `/settings#notifications` showed the stored value,
Save without changes kept it across a reload, then the dummy was
removed and notifications turned back off; the PR #361 finding does
not reproduce on current code. Not covered: host reboot from the
slim agent and a fresh git deploy, both waiting on a disposable
host. Before that, 2026-12-23 (sixth wave, low audit fixes),
leader server on `nightly+378f170` with agents updated past the old
worker build, covering PR #368 and #370 (15 closed low issues), then
`cbbd940` deployed the same morning: server, console and agent
containers recreated on it and the shipped console build carries the
server-held update run (`otaRun`), so a running update stays visible
after a reload; partial, because no real cluster update was started
to watch it live — that path rests on the e2e spec added with the fix.
Pass: service memory limit capped at node memory (#246), unknown
role refused 400 and unknown user delete 404 (#369), node answers
without disk-io/swap fields (#338), access logs carrying country
(#343). Partial, resting on regression tests or the shipped console
build for the unexercised part: health reason refresh (#295),
backup alert endings (#296, #371), console save-failure and
honest-label rendering (#329, #333, #335, #336, #337, #341, #342)
and one event stream per tab (#367; live stream sent snapshot and
node metrics, console subscribes only to `/events/nodes`). Retest
of #255 after the worker agent update: per-node Traefik file lists
answer 200 on all four nodes with per-node contents and `tako.yml`
only on the master; write/delete CRUD not exercised on production
routing, still partial. No production data changed; service count
unchanged. Before that, 2026-12-23 (fifth wave, medium audit fixes),
leader node on `nightly+054bd85` with the other three nodes still on
`nightly+b8a463c`, covering PR #360, #361, #363, #364, #365 and #366
(32 closed medium issues; #284 closed invalid earlier). Pass:
Compose limits refused with a warning on create and 400 on update
(#245), domain conflict at creation answering 409 with nothing
created (#273), replica change redeploying the live version into two
replica containers and Compose replicas refused (#277), wildcard and
localhost HTTPS refused with reasons (#278), profile handle/timezone
saved and read back, then restored (#308), backup plans answering
`[]` without a plan (#325), audit POST answering 405 with server-set
category/status on entries (#334), verifying another domain leaving
the saved domain settings unchanged (#359). Partial, resting on
regression tests for the unexercised part: interrupted Compose deploy
(#243), push-burst skipping (#244), cut-short and slow node updates
(#265, #266), autoscaler trigger (#269), preview hostname (#275),
maintenance state in health history (#279), alert per-channel
told/retry and recovery (#280, #281, #282), env-save redeploy failure
message (#290; the success path redeployed live), strict e2e mock
(#313), stream reconnect in a browser (#321; the live stream sent
ready, retry and heartbeats), unreadable-bucket warning (#324;
snapshot list answered normally), console save/dialog/action failure
messages (#326, #330, #331), template deploy (#332), per-node update
results (#327), notification test failures (#339), full API schema
comparison (#345; live answers spot-checked), invite write after a
failed read (#352), batch-save transaction rollback (#356; an
unknown key refused the whole batch unchanged) and settings forms
opened by direct link (#362). Disposable project and services removed
after; service count unchanged. Before that, 2026-12-22 (fourth wave,
audit fixes), leader
node on `nightly+e08868a` with the other three nodes still on
`nightly+b8a463c`, covering PR #355 and #357: compose settle check
passing a healthy stack with a one-shot job and failing an exiting
container (#248), split-stack volume guard refusing a second stack
on an idle volume (#242), per-domain port and SSL honoured (#272);
partial: deploy cancel ending cancelled with a live redeploy after
(#253), worker Traefik files refusing with 502 on the old worker
agents (#255). Disposable services removed after; service count
unchanged. Before that, 2026-12-22 (third wave, audit fixes), master
node on `nightly+d5f758f` with the other three nodes still on
`nightly+b8a463c`, covering PR #346, #347 and #348 (30 closed
issues): cron stepped ranges firing (#258), missing-domain 404
(#292), access-log scoping/merging/no raw line (#311, #318, #319)
with visitor country present, metrics range refusal and real
history (#320), project slug/environment rules (#344), env-var
saves validated and transactional (#298, #322), mask round-trip
(#304), create-form env vars stored (#302), PATCH env redeploy
(#293), `isSecret`/`is_secret` (#312), manifest test-code refusal
and admin gate (#299), unsigned webhook 401 (#300, partial: a
secret is configured here), member settings scoping (#301),
auto-deploy toggle surviving sync (#316, partial), pinned-commit
checkout failure (#249), host-port release and route removal
touching only the owning service (#251, #252), failed compose
deploy restoring the working compose file (#262), health-check
budget following the configured timing with auto-rollback (#267),
Dockerfile-change rebuild at the same commit (#268), maintenance
mode covering per-commit previews (#271) and route sync over the
newest revision for a `-r` slug (#276). Partial, resting on
regression tests for the unexercised part: health-history restart
ordering (#294), webhook repository equality (#315), sync
pagination past 100 (#317; live sync had 4 installations and 92
repositories), route-write failure failing the deploy (#263) and
retention timestamp ties (#291). One still-open bug corroborated
live: a compose deploy reported live while its container was
still health-starting (#248). Disposable project, services and
member account removed after; service count back to the original.
Second wave that day, four-node cluster on
`nightly+3ae5d75`, covering the fixes and features merged after the
first wave that day: dashboard reports failing services (#215),
service CPU/memory summed over containers (#216), a Compose service
without a path is refused when the repository file is a different
stack (#217), topology canvas with drag, pan, zoom and heartbeat
flow (#218), GitHub link in the navigation (#219), node drain with
blockers and 409 for new work (#221), service health history
(#222), plain-words console copy (#233) and the docs layout (#234).
No regressions found; disposable services removed after. First wave
that day, four-node cluster on `nightly+f239469`, covering the PRs merged since 0.5.0 (#199-#214):
Compose telemetry complete on every poll and restart warnings on the
cards (#171), image update check (#172), domain basic auth (#174),
certificate state per domain (#170), snapshot pin/download/delete
(#166), backup age on the dashboard (#180), alert rules firing for
genuinely restart-looping services (#179), service icons (#169),
cluster topology (#164), same-prefix services kept apart (#210),
stateless service moved between nodes (#151), .env paste diff
(#175) and the PTY terminal (#163). Two findings filed: dashboard
header ignores restarting containers (#215) and service CPU/memory
shows one container's sample (#216). Disposable services and
snapshots were removed after. Previous partial pass: 2026-12-21,
four-node cluster on `nightly+7cbd528`: node disk prune on the demo node reported
6,154,321,816 bytes reclaimed and disk usage fell by the same
amount, with every container and volume still present (#191); an
operator-set node name survived an agent restart (#190); Compose
restart count partial — containers now match their service, but
samples drop in and out between polls so multi-container stacks
rarely report every container at once (#171). Earlier the same day
on `nightly+6a90f79`: placeholder page including the router-name
fix on the node that broke (#176), inline Compose domain target
(#182), Traefik version display and upgrade refusal (#162), avatar
upload after the migration repair (#165), automatic node country
location (#102). Earlier the same day on
`nightly+8db95ea`: placeholder page (partial, #176 reopened), inline
Compose domain target, Traefik upgrade refusal. Earlier the same day on `nightly+403a9c3`
(v0.4.0): third worker joined, project editing, node OS logo, node
detail honesty, code editor scroll, Traefik upgrade confirmation,
compose own-network routing; avatar upload failed on this cluster
(#165, migration number collision). Previous partial
pass: 2026-12-19, cluster on `dev+6d218fc` (registry credentials,
autoscaling retest, canonical route retest, password change, CLI
reset-password, honest control-plane labels, stable release images).
Latest manual check: 2026-12-19, passkey with real Bitwarden confirmed working by the maintainer (#144), and the
compose-from-git default path retested live on `nightly+febf185` (#147).

## Deploy sources

- ✅ Deploy from GitHub via the connected GitHub App, including the repo
  picker listing synced repositories (2026-12-18, #56)
- ✅ Clone a private repository with a short-lived installation token; token
  absent from logs (2026-12-18)
- ✅ Deploy from a Dockerfile / public git URL
- ✅ Deploy a prebuilt image
- ✅ Deploy a Compose stack, including multi-container stacks with a database
- ✅ Compose stack from a git repository with the compose path set
  explicitly: clone, build from the repository compose file, container
  healthy, health endpoint answering, disposable service removed after
  (2026-12-19, #142)
- ✅ Compose-from-git with no compose path set: created the way the
  console creates it (type `docker-compose`, no path), the agent
  auto-detects the repository compose file, builds, and the stack goes
  live healthy; disposable service removed after (2026-12-19, #147).
  The first fix missed the console's `docker-compose` type name and the
  live retest caught it before this passed.
- ✅ Pull an image from a private registry with stored credentials:
  image absent locally, pull authenticated, deployment live, image
  present afterwards (2026-12-19)
- ✅ Wrong registry credentials fail the deployment fast with the real
  error as the headline: "pull failed ... 401 Unauthorized", no
  health-check timeout, no misleading no-such-container message
  (retested 2026-12-19, #117)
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
- ✅ After a tag deploy the service branch field stays on its branch;
  the tag is recorded on the deployment only (2026-12-18, #85)

## Domains and ingress

- ✅ Domain with automatic HTTPS via Let's Encrypt
- ✅ Compose service domains target a chosen container and port; two domains
  on one stack can point at different containers (2026-12-18, #41)
- ✅ Unknown compose target and target on a non-Compose service are rejected
- ✅ Custom SSL certificate type removed instead of stored-but-unused
  (2026-12-18, #80)
- ✅ Worker joins a host whose 80/443 are taken, via `--no-traefik`;
  preflight failure message suggests the flag; `--enable-traefik` on a
  worker that already has Traefik is a safe no-op (2026-12-18, #42)
- ⬜ Full cutover `--no-traefik` → `--enable-traefik` on a live host
- ⚠️ Domain behaviour on a node without Traefik: not-routed status and
  API rejection landed in code; live cutover proof still pending
- ✅ Fleet RAM total is reported correctly across nodes (#43)
- ✅ Domain path routing restricts paths and strips the prefix: a
  domain with path `/api` and `internalPath` `/` served `/api/` from
  the app root, `/other` and `/` returned 404 from the ingress, and
  `internalPath` persisted across reload (2026-12-19, #112; Compose
  services ignore domain paths by design).
- ✅ Maintenance mode on a live domain: enabling returns 503 on the
  canonical and custom domains, disabling restores 200 and healthy
  status (2026-12-18)
- ✅ Compose service with its own bridge network and a domain targeting
  its web container: container attached to both its own network and
  `tako-network` on deploy, domain answered 200 instead of 502;
  disposable service removed after (2026-12-21, #157)
- ✅ Domain passed inline at Compose service creation gets its target
  or is refused: a single-service stack stores that container as
  targetService, a multi-service stack without a target is refused
  with the services to choose from (2026-12-21, #182; the earlier
  same-day failure generated a route to a container that does not
  exist and returned 502 while the service reported healthy)
- ✅ Placeholder page for domains nothing is serving: undeployed and
  stopped domains answer 503 with Retry-After and noindex naming only
  the domain, JSON clients get JSON, the ACME challenge path is left
  to Traefik, a live service outranks it, and the Tako credit can be
  hidden from settings. The page is plain white with the Tako mark,
  the domain in monospace and a stopped/undeployed state line, no
  dark variant. Router names are unique per domain: on the node whose
  services carry an explicit dotted sslip.io domain, a new service's
  domain answered the placeholder before deploy and 200 after, where
  new routes previously stopped loading (2026-12-21, #176)
- ✅ WebSocket behind a Tako domain: upgrade handshake returns 101 and
  an echo frame round-trips through the ingress (2026-12-18)
- ✅ Large upload through the ingress: 50 MB POST body received intact
  (2026-12-18)
- ✅ Domain basic auth without a redeploy: a disposable domain
  answered 401 without credentials, 401 with a wrong password and
  200 with the right one; clearing the users opened it again, and
  only usernames were ever returned (2026-12-22, #174)

## Deployments

- ✅ Manual rollback to a previous deployment, ~10s, no non-200 responses
  observed during the swap; roll-forward likewise (2026-12-18)
- ✅ Automatic rollback on health-check failure restores the previous
  env snapshot: a deploy broken by an env change failed its health
  check, the rollback deployment passed health check and went live,
  env values were restored to the previous snapshot, service status
  ended healthy, and no further deployments looped (2026-12-19, #113).
- ✅ Concurrent deploys to the same service queue serially instead of
  colliding: three parallel triggers ran one after another, each
  superseding the previous, final deployment live (2026-12-18)
- ✅ Env change auto-redeploys without a manual deploy: new value was
  serving about 25s after the env update (2026-12-18)
- ✅ Agent restarted mid-build: deployment is reconciled to failed with an
  honest log line instead of hanging until timeout (2026-12-18)
- ✅ Drain before update and graceful shutdown
- ✅ Terminal and exec into Compose services by short service name,
  including custom `container_name` (2026-12-18, #49)
- ✅ Environment variables and secrets reach the container, masked in API
- ✅ Raw `.env` editor accepts `export KEY=value` lines (code landed
  2026-12-18, #85)
- ✅ Cron jobs run on schedule; failing commands record exit codes
- ✅ Autoscaling starts and stops real containers and the count
  converges to the replicas field: under a 2-core burn replicas 2
  settled at exactly 2 containers after one rolling-overlap sample,
  and back at replicas 1 it settled at exactly 1 within ~10s;
  containers never exceeded maxReplicas (retested 2026-12-19, #116)
- ✅ A superseded deployment no longer outranks the live one: after
  redeploying a different image the canonical domain served the new
  version within ~10s and kept serving it on every check for two
  minutes; the old container stays only as rollback retention
  (retested 2026-12-19, #119)
- ✅ Replicas > 1: traffic spreads across replicas (30 requests split
  10/11/9), scale back down to 1 works, and a killed replica leaves
  the load-balancer rotation: 30/30 requests returned 200 after one
  of three replicas was killed, and again 30/30 after 15s
  (2026-12-19, #111)

## Resource limits

- ✅ CPU/RAM limits are applied to the container and survive redeploy
- ✅ CPU limit enforced under load: 0.25 core held at ~25% of one core
  across repeated samples (2026-12-18)
- ✅ Memory limit enforced: allocation past 128 MB is OOM-killed, no swap
  escape (2026-12-18)
- ✅ OOM kills are visible: `oomKills` counted, `lastOomAt` carries the
  real kill time, warning on the overview, and service metrics are real
  samples at real times, newest seconds old (2026-12-18, #86)

## Nodes and updates

- ✅ Worker enrollment over mTLS with one-time token and CA fingerprint
  pinning; external worker verified (2026-12-17)
- ✅ Third worker joined the production cluster over mTLS, ingress
  restricted to that worker's address, node online with agent and
  Traefik healthy (2026-12-21)
- ✅ Node OS shown as logo only in card and table lists, full OS name
  in the logo tooltip; node detail shows logo plus full OS text
  (2026-12-21, #159)
- ✅ Node detail has no duplicated Agent Report tab and no invented
  load average or hardcoded health/transport claims; Agent & Engine
  card shows agent version, Docker Engine version, kernel, heartbeat,
  and network rx/tx (2026-12-21, #160)
- ✅ Traefik upgrade opens a confirmation dialog stating the pinned
  image pull, container recreate, and brief ingress interruption, and
  can be cancelled; an upgrade the agent never received is refused
  (offline agent 409, rejected dispatch 502, audit only after the
  agent accepts, verified from deployed code and tests, not by
  killing a production agent); the node's running Traefik version is
  reported next to the pinned one on every node
  (`GET /nodes/{id}/traefik/version`, 2026-12-21, #162)
- ✅ Nodes are placed automatically at the country of their public
  IP, resolved on the master from the bundled offline database:
  every node reported `locationSource: auto` with its country, and
  the console cards show the country name with no manual placement
  (2026-12-21, #102)
- ✅ An operator-set node name survives its agent registering again:
  all four nodes renamed, the demo node's agent restarted, and the
  name was still the operator's afterwards. The deploy that carried
  the fix had already reverted three names before the new master
  was answering, so they were set once more (2026-12-21, #190)
- ✅ Node disk prune removes dangling images and build cache and
  reports real numbers: on the demo node the agent reported 40
  images deleted and 6,154,321,816 bytes reclaimed (5,997,910,463
  of it build cache), disk usage fell from 32,050,221,056 to
  25,897,398,272 bytes, and the container and volume lists were
  identical before and after, every service healthy
  (2026-12-21, #191)
- ✅ Commit-based build identity on master and agents; update check against
  the upstream branch
- ✅ One-click OTA update of a two-node cluster, worker before master,
  snapshot first, Traefik not restarted (2026-12-18)
- ✅ Incoming commit titles shown before updating: 17 titles listed by
  the version check before the OTA (2026-12-18)
- ✅ Login session survives a server restart: the same token was
  accepted after restarting the server container (2026-12-18, #78)
- ✅ Compose service status recovers after an agent outage: with each
  agent stopped for 35s in turn, Compose services went unhealthy and
  returned to healthy on their own within about 20s of reconnect,
  no redeploy, domains answering throughout (2026-12-18, #92)
- ⚠️ Stable release images are public and pullable without login, and
  the v0.3.1 server image boots standalone with `/health` answering
  200; the installer refuses switching a recorded channel, combining
  `--version` with `--nightly`, and a malformed `--version`
  (2026-12-19, #127/#129). A full stable install on a fresh host is
  not tested yet
- ⬜ Updating a stable cluster from the console by pulling release
  images: needs a stable cluster and a release newer than the one it
  runs (#130)
- ⬜ Manual rollback of an OTA cluster update
- ⬜ Uninstall / unenroll a worker on a disposable host
- ✅ Move a stateless service to another node: preview refused a
  Compose stack and a stopped service with reasons and warned that
  the domain still pointed at the old node; the move deployed on
  the target, flipped the service's node only once live, removed
  the old container from the source, and the service answered on
  the target (2026-12-22, #151)
- ✅ Cluster topology view: master left, workers right, services
  grouped by project per node, heartbeat-labelled connection
  lines, no layout breakage (2026-12-22, #164)
- ✅ Stopping a service whose name is a prefix of another
  (`verify-web` next to `verify-web-api`) left the other service
  running with its route intact (2026-12-22, #210)

## Backup and restore

- ✅ Cluster snapshot to S3-compatible storage (R2) with checksum
- ✅ Snapshot restore: state returns, login and settings intact
- ✅ Per-service volume backup and restore (#33)
- ✅ Host reboot: agent, Traefik, and services recover on their own
- ✅ External backup (restic) restore proven against a real snapshot,
  database integrity check clean (2026-12-18)
- ✅ Snapshot pin, download and delete: a disposable snapshot was
  pinned, downloaded byte-for-byte, unpinned and deleted once a
  newer one existed; deleting the newest was refused with 409 and
  the reason; every step audited. S3 copies not exercised, no
  bucket on this cluster (2026-12-22, #166)
- ✅ Backup age on the dashboard: the Backups card showed the last
  cluster snapshot's age and location and said plainly that no
  schedule is set, matching `GET /backups/status`
  (2026-12-22, #180)

## Accounts and security

- ✅ Invite flow end to end: invited member accepted, logged in,
  listed services, was refused an admin-only action with 403, and
  reusing the invite token was rejected (2026-12-19)
- ✅ Avatar upload on a cluster that already consumed migration version
  18 before `user_avatars` existed: after the repair migration a
  valid PNG uploads with 200, the stored avatar is served back as a
  re-encoded JPEG, a non-image is rejected with 400, and deleting
  returns 204 with no avatar left behind (2026-12-21, #165)
- ✅ Expired invite is rejected with "This invitation has expired"
  (2026-12-19)
- ✅ Password change: wrong current password rejected, old password
  stops working, new password works, other existing sessions are
  revoked (401) while the changing session stays signed in
  (retested 2026-12-19, #118)
- ✅ CLI reset-password: `tako-server user reset-password <email>
  --generate` resets the password, signs out all sessions, and the
  generated password logs in while the old one is rejected; unknown
  email and missing arguments fail with clear errors, and without a
  terminal or --generate it refuses instead of reading a password
  from stdin (2026-12-19, #120)
- ✅ Audit log records deploys, snapshots, restores, setting changes
- ⬜ TOTP two-factor login end to end with a real code
- ✅ Passkey ceremonies against a software authenticator shaped like
  Bitwarden's (ES256, "none" attestation, discoverable, user verified,
  backup flags, no attachment) in automated tests, not a live browser:
  register, sign in as the credential's owner rather than the first
  user, bare credential id refused, unregistered credential refused,
  signature from another key refused, user handle naming someone else
  refused, challenge used once and expiring, one user cannot list,
  finish or delete another's passkey (2026-12-19, #144)
- ✅ Universal passkey ceremony with no attachment restriction, like
  other websites: the browser offers the authenticators it has, and
  real Bitwarden is confirmed working by the maintainer
  (2026-12-19, #144)
- ✅ GitHub App private key, webhook secret, and client secret stored
  encrypted at rest; repository sync still works (2026-12-18, #84)
- ✅ Creating a service on an unregistered node is refused (code landed
  2026-12-18, #85)
- ✅ Session revocation: deleting another login session kills its token
  immediately (401) while the current session keeps working; logout
  likewise (2026-12-18)

## Console

- ✅ Mobile layout with bottom tab bar (desktop verified; phone viewport
  checked by hand)
- ✅ No hardcoded status cards: DNS instructions and master-daemon cards
  removed, replaced with one honest DNS hint (#50)
- ✅ GitHub App connect return flow reports success with account and repo
  count (#53)
- ✅ Project name, slug, description, and environment editable; a slug
  conflict returns the server's 409 (2026-12-21, #158)
- ✅ Traefik config code editor scrolled to the bottom of a file with
  the line-number gutter and code staying aligned in one scroll
  container (2026-12-21, #161)
- ✅ Paste .env diff: added variables listed with secrets masked, a
  multiline quoted value preserved, comments ignored, a broken line
  named by number with Apply disabled until fixed; cancelled
  without applying (2026-12-22, #175)
- ✅ Service icons: favicon refresh fetched real icons served from
  the master origin and shown in the service list; a domain with
  no favicon returned an honest error. Uploaded-logo override not
  exercised (2026-12-22, #169)
- ✅ Service terminal is one PTY shell: working directory persists
  across commands, output flood stays controllable through the ack
  flow, exit reports its code. Tab completion not proven, the test
  container only had busybox sh (2026-12-22, #163)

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
- ✅ One host port already in use drops only that binding and says so
  in the deployment log, keeping the other mappings live
  (retested 2026-12-19 on a clean stable install, #37)
- ✅ Redeploy of a service that locks a file in a bind mount or named
  volume: the old container stops first, the redeploy succeeds, and a
  watcher never saw two containers of the service running at once
  (2026-12-25, `nightly+5e9c185`, #408)
- ✅ Failed redeploy of a service with TCP and UDP host ports, with a
  bind mount, with a named volume, and without a mount: after the
  auto-rollback the ports are published and answering again, data
  intact; the original DNS service of the issue redeployed clean and
  answered from outside on 53 tcp/udp and 853 (2026-12-25, #408)
- ⚠️ The same when the rollback itself fails, and with auto-rollback
  switched off: covered by the PR #409 regression tests, not induced
  live (#408)
- ⚠️ Database services (Postgres, MySQL, Redis, Mongo) create containers
  and volumes; early builds failed them with an HTTP health probe against
  the database port (#10). PostgreSQL 17 and Valkey 8 retested 2026-12-23 in a
  throwaway container: healthy, and the shown addresses connect (#383).
  The default PostgreSQL version (19.0) and pgvector pass there too (#387, #388)
- ✅ Compose stack with database, queue worker, and scheduler containers
  running as one service
- ✅ Deleting a service removes its containers and routes; foreign
  containers with a matching slug are left alone (#1)
- ✅ Redeploy keeps the service healthy and the domain answering

## Observability

- ✅ Restart count and last exit per container: after the one-shot
  stats fix, all 6 containers of two multi-container Compose stacks
  were reported on every poll, restart counts included, while both
  stacks were genuinely restart-looping (counts over 100). The
  cards showed the restarting warning, and a service whose worker
  had restarted 112 times showed that flag with its last exit.
  This replaces the partial of 2026-12-21, when samples dropped
  in and out between polls (2026-12-22, #171)
- ✅ Dashboard header reports failing services: with a disposable
  service in error state it showed a red "1 failed" badge, "Services
  14/17 1 failed" and a banner naming the service and since when,
  instead of "All systems operational" (2026-12-22, #215; the
  failing state was the original finding that morning)
- ✅ Service CPU/memory is the sum over all containers: values for
  multi-container stacks were stable across polls (1,131 MB and about 1,503 MB) instead of jumping between single
  containers (2026-12-22, #216)
- ✅ A Compose service without a file path whose stored stack differs
  from the repository file is refused before anything runs, naming
  the missing services and the path that matches the stored stack;
  no containers were created (2026-12-22, #217)
- ✅ Node drain: preview lists blockers per service; draining moved
  the one movable disposable service to the target, left Compose
  stacks running with reasons, refused creating a service on the
  draining node with 409 and a plain reason, and stop-draining
  returned the node to normal (2026-12-22, #221)
- ✅ Service health history: uptime and 24-hour/7-day timelines on
  the service page; a disposable failing service recorded stopped
  then down with the cause, 0% up (2026-12-22, #222)
- ✅ Topology canvas: drag a node and its line follows, pan, zoom,
  fit, reset layout, animated heartbeat flow on the lines
  (2026-12-22, #218)
- ✅ GitHub link in the navigation ("Star on GitHub") points at the
  repository (2026-12-22, #219)
- ✅ Console copy in plain words: the Compose editor header states
  the real file ("Compose file: compose.infra.yaml"), settings and
  dashboard no longer use invented subsystem names (2026-12-22,
  #233)
- ✅ Docs layout: content column sits next to its table of contents
  with a normal gutter and a code block is one box with the copy
  button inside (2026-12-22, #234)
- ✅ Certificate state per domain: every custom domain reported a
  valid certificate with issuer, expiry and days left; generated
  sslip.io hosts are excluded by design. Expiring, default and
  mismatch states not exercised live (2026-12-22, #170)
- ✅ Image update check: two `latest` services reported a newer
  image with digests, a pinned-version service reported current,
  Compose and Dockerfile services were refused with a reason, and
  nothing was pulled (2026-12-22, #172)
- ✅ Clean hourly worker restart no longer reads as five minutes of
  restarting: on the master node updated to `nightly+11552e7`, a
  compose worker recycling itself on schedule (clean exit 0) was
  recorded as `restarting ... restarted, exit code 0` followed by
  `running` 43 ms later, with the real stopped/started times; the
  last pre-fix cycle the same evening had shown five minutes of
  `restarting`. Older false entries remain inside the 24h uptime
  window until they age out (2026-12-22, #238)
- ✅ Service container logs endpoint returns real lines per compose
  container: `container-logs?containerName=worker&tail=5` returned
  the worker's actual log lines after its hourly recycle, the
  scheduler and default containers answered through the same
  endpoint, `tail=0` was refused with 400 and a container outside
  the service scope with 403, on `nightly+11552e7`
  (2026-12-22, #239)
- ✅ Audit-fix batch on `nightly+d5f758f` (master node; the other
  nodes were still on `nightly+b8a463c`, so agent fixes are only
  proven on the updated node): stepped-range cron fired on
  schedule (#258); deleting/promoting a missing domain answers
  404 (#292); unknown-service access logs 404, global access logs
  merge all four nodes with visitor country and no raw Traefik
  line (#311, #318, #319); unknown metrics range 400 and real
  history series (#320); project slug/environment validation and
  consistent slug conflict (#344); duplicate env keys refused
  with stored values intact for service and project saves (#298,
  #322); mask round-trip preserves the stored value in the
  redeployed container (#304); create-form env vars stored and
  applied (#302); PATCH `envVars` redeploys and applies (#293);
  `isSecret` and legacy `is_secret` both stored secret (#312);
  manifest `test-` code forwarded to GitHub and refused, member
  gets 403 (#299); member settings limited to allowed keys with
  invites/GitHub config 403 (#301); auto-deploy toggle survives
  a live sync (#316); pinned nonexistent commit fails at clone
  instead of building the branch tip (#249); releasing one
  service's host port and deleting its routes left a same-prefix
  service's container, routes and preview untouched (#251,
  #252); failed compose deploy restored the previous compose
  file with the running container healthy (#262); health-check
  budget followed the configured timing (failed at ~90s, not the
  old 35s cap) and auto-rolled back live (#267); changing the
  Dockerfile setting rebuilt at the same commit instead of
  reusing the cached image (#268); maintenance mode 503s both
  canonical and per-commit preview hosts and restores after
  (#271); route sync for a `-r` slug balances only over the
  newest revision (#276). Disposable project/services/member
  removed after (2026-12-22, PR #346, #347, #348)
- ⚠️ Same batch, partial: unsigned webhook 401 but a secret is
  configured on this cluster, so the no-secret case rests on
  tests (#300); webhook repository equality and the toggle being
  honoured by a signed push not exercised live (#315, #316);
  sync pagination past 100 not exercised (4 installations, 92
  repositories live) (#317); health-history changes read back in
  event-time order but simultaneous-restart insertion not
  reproduced (#294); route-write failure not induced on a live
  node (#263); retention pruning observed keeping the newest
  revision but the timestamp tie not reproduced (#291)
  (2026-12-22)
- ❌ Compose deploy still reported live while its container was
  health-starting and not yet serving, corroborating the open
  issue on `nightly+d5f758f` (2026-12-22, #248)
- ✅ Audit fix batches PR #349, #350, #351, #353, #354 live on the
  leader node on `nightly+e0f2ed7` (workers still on
  `nightly+b8a463c`): same slug in another project refused 409
  naming node and project (#250); stop really exited the container
  and start brought it back (#256); branch/repository edits persist
  (#303); domain verify with a wrong expected IP returns
  `ok: false` and a partial domain save preserves DNS/SSL state
  (#309); fresh audit entries carry the real actor (#310);
  clearing a volume backup bucket/prefix persists (#328); saving
  the backup schedule keeps `lastBackupAt` and fires no immediate
  snapshot (#340); service backup with no bucket records
  `local_only`, no S3 claim (#289). Disposable projects/services
  removed after (2026-12-22)
- ⚠️ Same batches, partial: failing-dump backup path since induced
  live and honest (2026-12-23); rollback of a real never-live
  deployment not exercised,
  bogus id refused 404 (#260); maintenance traffic not re-probed
  (#270); domain route-sync warning and replace-failure paths not
  induced (#257, #274); console manifest state check not exercised
  in a browser, bogus code rejected 400 (#314); completed snapshot
  verified on disk at recorded size, failing archive write not
  induced (#259); schedule-timing, S3, GitHub disconnect/sync,
  agent reconnect, node drain, compose rollback, OTA rollback and
  down-alert paths rest on regression tests, not induced on the
  production cluster (#285, #286, #287, #297, #323, #305, #306,
  #307, #247, #254, #261, #264, #283) (2026-12-22)
- ✅ Audit fix batches PR #355 and #357 live on the leader node on
  `nightly+e08868a` (workers still on `nightly+b8a463c`): healthy
  compose stack with a one-shot job live in about 12 s, container
  exiting 1 failed the deploy with its output in the log (#248);
  second stack declaring an idle volume's name refused before
  starting, no container created (#242); domains on one service
  kept their own port and SSL — port 80 SSL-off 200 over HTTP,
  port 8080 SSL-off 502, port 80 SSL-on 301 to HTTPS (#272).
  Disposable services and the probe volume removed after
  (2026-12-22)
- ⚠️ Same batches, partial: cancelling a compose deploy during the
  settle check ended it cancelled and a redeploy went live, but the
  already-created web container kept running; overlapping deploys
  and the 15-minute self-stop not exercised (#253). Worker Traefik
  file list returned 502 naming the too-old agent on all three
  workers instead of the leader's files; worker file CRUD waits for
  the worker agent update (#255) (2026-12-22)

- ✅ Container logs readable from the console and API
- ✅ Service metrics returned (freshness questioned in #86)
- ✅ Deployment history with status transitions queued → building →
  deploying → live, and honest failure states
- ⚠️ Cancelled deployment history disappears when the service is deleted
- ✅ Node list shows online state, ingress status, and per-node resources

## Notifications and integrations

- ⚠️ Notification channel configuration is stored; a test send to a real
  Discord/Telegram webhook has not been proven end to end
- ⚠️ Alert rules evaluate correctly: the six defaults are enabled
  and `service_down` fired for two genuinely restart-looping
  services with no delivery failures recorded, but this cluster
  has no channel configured, so delivery to a real destination is
  still unproven (2026-12-22, #179)
- ✅ GitHub App installation syncs repositories across personal and
  organization accounts
- ✅ Repository picker in the create-service dialog lists the synced
  repositories per account (#56)
- ✅ Build cache reuse and invalidation: second build of the same repo
  hit the layer cache (35s against 81s, 2026-12-18); changing a
  dependency file copied into the image produced a new image with the
  new content on redeploy, no stale layer (2026-12-19)
- ⬜ GitLab, Bitbucket, or Gitea providers (not implemented)

## Validation and honesty checks

- ✅ Negative or absurd CPU/RAM limits are rejected with a clear error
  (retested 2026-12-19 on a clean stable install, #15)
- ✅ Invalid cron schedules are rejected with the field and bounds named
  (retested 2026-12-19 on a clean stable install, #16)
- ✅ Trigger type and tag pattern are validated; invalid values rejected
- ✅ Unknown compose domain target rejected with a clear error
- ✅ No hardcoded status anywhere it was checked: version identity,
  ingress badge, and update availability all come from real state; the
  cards that did not were removed (#50)
