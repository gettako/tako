# Manual testing

What has not been proven on a running cluster yet. Unit tests and browser tests with
a mocked API do not count. What passed, with dates and evidence, is in
[TESTING-HISTORY.md](TESTING-HISTORY.md).

- A change that needs a live test adds a row here.
- A row that passed leaves this file and becomes an entry on top of the history.
- A pass older than the code it covered is a claim, not evidence: put the row back.

| Last live test | Version | Where |
|---|---|---|
| 2026-12-26 | v0.6.5 | Fresh single-node cluster, installed with `install.sh` |
| 2026-12-26 | `nightly+78e8efa` | Five-node cluster, updated over the air |

## Not tested on a cluster

| Area | What is left | Issue |
|---|---|---|
| Nodes | Enrolling a worker again after its state or certificate is lost | |
| Nodes | Removing a worker with uninstall: the node and its routes are gone | |
| Nodes | A node that goes offline in the middle of a deployment and comes back | |
| Nodes | A host reboot with the current agent | |
| Nodes | An ARM64 worker, and an IPv6-only or dual-stack host | |
| Restore | Restoring a cluster while a worker renewed its certificate after the snapshot | #462 |
| Restore | Avatars and uploaded service icons after a restore | #463 |
| Certificates | A worker that renews its certificate by itself, and one that misses the answer | #438 |
| Certificates | A site certificate close to expiry, and recovery after ACME failed | |
| Updates | Updating a stable cluster from the console to a newer release | #130 |
| Updates | Rolling back an update by hand | |
| Traefik | Saving a file with broken YAML on a worker (the master passed) | #480 |
| Traefik | Writing and deleting files on a worker | #255 |
| Traefik | Going from `--no-traefik` to `--enable-traefik` on a live host | |
| Deployments | A rollback that fails itself, and a failed deployment with auto-rollback off | #408 |
| Deployments | Two overlapping deployments, and the stop after 15 minutes | #253 |
| Deployments | A full disk during a build: it is reported and other services keep running | |
| Volumes | A volume restore whose stop or start fails | #442 |
| Backups | The S3 objects of a bucket that was removed from the settings | #446 |
| Databases | KeyDB and Percona | #391 |
| Accounts | A password reset from the command line removes the passkeys | #441 |
| Accounts | A two-factor code that is used twice | #418 |
| Notifications | Delivery to a real Discord and Telegram channel | #179 |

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
| Traefik editor | Dialogs for changed, broken and deleted files | #426 |
| Settings | Audit export, Git accounts, and the last admin staying an admin | #424 |
| Dashboard | Requests that an idle tab still sends | #428, #470 |

## Needs a person with a device or an account

| What | Issue |
|---|---|
| The console on a real phone: bottom bar, filters, dialogs, terminal and forms | #487 |
| A new GitHub App from the browser: installed, configured, and a push that deploys | #399, #81 |
| Removing the GitHub App from one of several accounts | #447 |
| Two-factor sign-in with a real authenticator app, and with a wrong code | |
| Sign-in with a passkey and with an invite over HTTPS, and removing a passkey | #417, #144 |
| Staying signed in through an update, in a browser | #78 |
| A domain from a registrar, until its DNS state turns green | |
| Installing on a new VPS with nothing but the public instructions | |
