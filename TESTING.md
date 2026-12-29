# Manual testing

What has not been proven on a running cluster yet. Unit tests and browser tests with
a mocked API do not count. What passed, with dates and evidence, is in
[TESTING-HISTORY.md](TESTING-HISTORY.md).

- A change that needs a live test adds a row here.
- A row that passed leaves this file and becomes an entry on top of the history.
- A pass older than the code it covered is a claim, not evidence: put the row back.

| Last live test | Version | Where |
|---|---|---|
| 2026-12-29 | `nightly+5a942a9` | Five-node production cluster, 23 services: everything since v0.7.0, see history |
| 2026-12-28 | #393 before its release | Local three-node cluster in Incus: `traefik.yml` of a worker, Restart Traefik and the access log |
| 2026-12-28 | `b3793af`, then the fixes of #523 and #533 | Disposable virtual machine, 2 vCPU and 4 GB: Fugu settings, bans and uninstalling |
| 2026-12-28 | `nightly+d7a69ce` | Five-node production cluster, 24 services |
| 2026-12-27 | `nightly+2169abc` | Two servers, a master with 2 vCPU and 4 GB and a worker with 1 vCPU and 2 GB: Fugu |
| 2026-12-26 | v0.6.5 | Local three-node cluster in Incus, updated from an install of 2026-12-16 |
| 2026-12-26 | v0.6.5 | Fresh single-node cluster, installed with `install.sh` |
| 2026-12-26 | `nightly+78e8efa` | Five-node cluster, updated over the air |
| 2026-12-26 | `nightly+4243513` | Five-node production cluster, updated over the air from `nightly+a772448`; disposable Compose service on the master |

## Not tested on a cluster

### v1 release checks

The v0.7.0 source-build upgrade passed with two local workers and a
disposable database. The installed-cluster checks remain open:

| Check | What is needed |
| --- | --- |
| Stable OTA from the last 0.x release, with a worker before the master, followed by rollback (#539, #540) | An installed 0.x cluster, the v1 candidate release artifacts and permission to update and roll back the test nodes |
| Install the released Fugu image and verify policies for field exceptions, manual bans and restarts (#527, #538, #547) | Published and pinned Fugu release artifacts, then a worker running Traefik and CrowdSec |
| Attribute rare HTTP 503 responses during normal traffic on a saturated host (#576) | A disposable 2-vCPU node and per-request records from Traefik, Fugu and the application. Keep Traefik's origin and downstream statuses for the affected requests |
| Published Compose ports and the client address behind a proxy (#541) | A worker with a published TCP port and a service behind a CDN or reverse proxy |
| Restore a scheduled encrypted snapshot to a fresh master (#544) | The candidate build, a test S3 bucket and a disposable replacement master |
| Rotate the CA while one real worker is offline (#545) | An installed cluster with at least two enrolled workers and permission to disconnect one |
| Restore a database from the console in a browser (#546) | A disposable service on an installed cluster. The API restore and HTTPS maintenance preview passed on the production test services |
| Route to an external upstream and enforce project membership (#472, #550) | The candidate changes and an installed cluster with a separate upstream and test member accounts |

| Area | What is left | Issue |
|---|---|---|
| Nodes | Enrolling a worker again with a released version: passed on a local cluster with the code of the fix | #489 |
| Nodes | Removing a worker with uninstall: the node and its routes are gone | |
| Services | A Compose volume of many gigabytes on the overview. Named volumes with sizes and bind mounts passed on the cluster (2026-12-29, `nightly+5a942a9`) | #358 |
| Services | Maintenance preview link from the console in a browser, with a domain password and Fugu in front, and the service actions on desktop and phone widths. Visitor 503, six-hour link, cookie, revocation and ending maintenance passed through the API on an HTTPS domain (2026-12-29, `nightly+5a942a9`) | #557 |
| Nodes | A host reboot with the current agent | |
| Nodes | Diagnostics of a node with a stopped container and one that is offline. A healthy node passed, with no secret or env value in the report (2026-12-29, `nightly+5a942a9`) | #413 |
| Nodes | An ARM64 worker, and an IPv6-only or dual-stack host | |
| Certificates | A new domain kept Traefik's default certificate for about 10 minutes, with nothing about ACME in its log, until Traefik was restarted. Seen once (2026-12-27, `nightly+2169abc`), cause unknown. Try again with the log level of Traefik on `DEBUG` | |
| Certificates | A site certificate close to expiry, and recovery after ACME failed | |
| Certificates | **Try again** for a late certificate, and the reason in the console in a browser. A name Let's Encrypt refuses showed its reason and Try again rechecked it; a valid domain refused the retry (2026-12-29, `nightly+5a942a9`) | #543 |
| Updates | Updating a stable cluster from the console to a newer release | #130 |
| Updates | Rolling back an update by hand | |
| Traefik | Moving HTTPS routes and their certificates from another Traefik to a worker; plain HTTP passed on a local cluster | |
| Traefik | Turning the access log off and on for the whole cluster. Editing a worker `traefik.yml`, refusing invalid YAML, and Restart Traefik passed on a worker (2026-12-29, `nightly+5a942a9`) | #393 |
| Updates | A master updated from v0.7.0 to the per-table schema, and moving back. The production master updated over the air and runs 39 per-table migrations, integrity ok (2026-12-29, `nightly+5a942a9`) | |
| Deployments | A rollback that fails itself, and a failed deployment with auto-rollback off | #408 |
| Deployments | Two overlapping deployments, and the stop after 15 minutes | #253 |
| Deployments | A full disk during a build: it is reported and other services keep running | |
| Deployments | Compose services with `./` paths after an update to a released version: the first deploy moves their data out of `/tmp`, and with a large folder. Passed on a worker of a local cluster; a new stack on the production master wrote `./data` under the agent data folder on the host, not `/tmp` (2026-12-26, `nightly+4243513`) | #493 |
| Deployments | A deployment that fails before it starts anything leaves the service healthy, on a released version: an app from Git whose build fails. One that replaced containers and failed shows error. Compose with a missing env file passed on a worker of a local cluster and on the production master with auto-rollback on (2026-12-26, `nightly+4243513`) | #498 |
| Deployments | A Compose service with a repository but no compose file in it: existing data in `./` moves at the next deploy, and going back when the new stack does not start. `build: .` passed on a worker of a local cluster and on the production master (2026-12-26, `nightly+4243513`) | #499 |
| Deployments | The log of a build that prints colors. A service log with colors is shown as plain text (2026-12-26, `nightly+4243513`); no colored build log was produced, the agent had no buildx and the classic builder ignored `dockerfile_inline` | #496 |
| Deployments | A Compose service created through the API with the type `docker_compose` and a repository with a `Dockerfile`, and with the Compose file only in the repository. A stored Compose file passed (2026-12-29, `nightly+5a942a9`) | #551 |
| Volumes | A volume restore whose stop or start fails | #442 |
| Backups | The S3 objects of a bucket that was removed from the settings | #446 |
| Databases | KeyDB and Percona | #391 |
| Accounts | A password reset from the command line removes the passkeys | #441 |
| Accounts | A two-factor code that is used twice | #418 |
| Notifications | Delivery to a real Discord and Telegram channel | #179 |
| Notifications | A heartbeat to a real monitoring service while the master is stopped. The signed webhook reached a real receiver and the heartbeat arrived every minute (2026-12-29, `nightly+5a942a9`) | #542 |
| Fugu | The figures of Fugu on the node page right after an installation. They said "Unknown" for up to 30 seconds (2026-12-27, `nightly+2169abc`); fixed after it, partial pass on the cluster (2026-12-28, `nightly+d7a69ce`) | |
| Fugu | The full address of an attack, and Inspect | |
| Fugu | The warning text in the console, and a published port answering from the internet. `openPorts` and the direct host port passed (2026-12-29, `nightly+5a942a9`) | #541 |
| Fugu | Deleting all from one address while one node is offline. Retention from the console and forgetting one address passed (2026-12-29, `nightly+5a942a9`) | #548 |
| Fugu | The levels of health: stop the CrowdSec container on a node, with and without visitors, and start it again | #532 |
| Pages | The pages for visitors on a cluster: unknown domain, first deployment, stopped, maintenance, cancelled password, and the new pages of Fugu. They passed with a real Traefik on one machine; partial pass on the cluster (2026-12-28, `nightly+d7a69ce`) | |
| Fugu | Changing settings with real visitors, on a worker with 1 vCPU and 2 GB while two CrowdSec run, and with a service that refuses unchecked requests. Passed on a virtual machine with test requests | #523 |
| Fugu | Lifting a ban that Fugu began, and a ban that holds when Tako is updated. A manual ban, lifting it, and holding over a Fugu restart passed (2026-12-29, `nightly+5a942a9`) | #525, #547 |
| Fugu | The list of banned addresses in a browser on a cluster, and a banned IPv6 network. The API passed on a virtual machine | #523 |
| Fugu | Closing the tab during an uninstallation on a cluster with several nodes. Passed on a virtual machine by dropping the request | #533 |
| Fugu | Real visitors in Monitor: which honest requests match a rule | |
| Fugu | The daily rule update over several days, and 10,000 connections at once | |
| Tako Pro | A licence that ends on a running cluster. Installing, a licence, its revocation and removal passed with a test key (2026-12-27). The console page showed the trial as a 30-day email request and Activate disabled, with no active trial or Pro status (2026-12-28, `nightly+d7a69ce`, #508) | |

## Not clicked through in a browser

The API or the browser tests passed; the console was not used against a cluster.

| Page | What is left | Issue |
|---|---|---|
| Services | Create dialog and Not Deployed state on a phone | #396, #397 |
| Services | Terminal over HTTPS through Traefik, and its prompt | #394, #417 |
| Services | Maintenance button, and the chart at 15 minutes | #420, #422 |
| Services | The reason shown when a start is refused during a volume restore | #466 |
| Deployments | Loading and error states, and the log of a running and a failed one on a phone | #427, #487 |
| Nodes | Actions with their confirmations, and the topology | #394, #164 |
| Live | Access log filter | #414 |
| Live | Several nodes in one country next to each other on the map | |
| Traefik editor | Dialogs for changed, broken and deleted files | #426 |
| Traefik editor | The warning on `traefik.yml` and Restart Traefik, with a Traefik that comes back and one that does not | #393 |
| Settings | Traefik access log: the dialog, what each node did, and the notice on the Live page | #393 |
| Settings | Audit export, Git accounts, and the last admin staying an admin | #424 |
| Dashboard | Requests that an idle tab still sends | #428, #470 |

## Needs a person with a device or an account

| What | Issue |
|---|---|
| The console on a real phone: bottom bar, filters, dialogs, terminal and forms | #487 |
| A new GitHub App from the browser: a push that deploys | #81 |
| Removing the GitHub App from one of several accounts | #447 |
| Restoring a database backup from the console in a browser. Restoring into the same service and into a new copy passed through the API, original untouched (2026-12-29, `nightly+5a942a9`) | #546 |
| Create an encrypted cluster snapshot on schedule, restore it on a fresh master from the real S3 bucket with the saved key, and restore a previous unencrypted archive. A manual encrypted snapshot, wrong-key refusal, and decrypting it outside passed (2026-12-29, `nightly+5a942a9`) | #544 |
| Two-factor sign-in with a real authenticator app, and with a wrong code | |
| Sign-in with a passkey and with an invite over HTTPS, and removing a passkey | #417, #144 |
| Staying signed in through an update, in a browser | #78 |
| A domain from a registrar, until its DNS state turns green | |
| Installing on a new VPS with nothing but the public instructions | |
