# Security Policy

Tako controls the servers it runs on, so a flaw in it can reach everything on them. Thank you for
reporting one privately.

## Supported versions

Tako is pre-1.0. Only the latest release and the current `main` branch receive security fixes; there are no backports.

| Version              | Supported          |
| -------------------- | ------------------ |
| Latest `0.x` release | :white_check_mark: |
| `main`               | :white_check_mark: |
| Older releases       | :x:                |

Operators running Tako in production should update regularly (**Settings → Update Platform** in the console) and take a snapshot first.

## Report a vulnerability

**Please do not open a public issue, pull request or discussion.**

1. **GitHub (preferred):** [report it privately](https://github.com/gettako/tako/security/advisories/new).
   The same form is under **Security → Report a vulnerability** in this repository. Only you and the
   maintainer can read the report.
2. **Email,** if you cannot use GitHub: [security@octopy.dev](mailto:security@octopy.dev)

A good report contains:

- The affected part (`server`, `agent`, `console`, an image or the installer) and its version or commit.
- The steps to reproduce it, or a minimal proof of concept.
- The impact: what an attacker can do, and what access they need first.
- A fix or a workaround, if you know one.

Leave out real secrets and personal data. If you came across some, say so without sending them.

## Scope

In scope:

- The master server, the agent and the console in this repository.
- The installer (`install.sh`) and the official images, `ghcr.io/gettako/tako-*`.
- [Fugu](https://github.com/gettako/fugu), the optional firewall. It has [its own
  policy](https://github.com/gettako/fugu/blob/main/SECURITY.md), and a report that reaches the
  wrong repository is still welcome.

Out of scope:

- CrowdSec, Traefik, Docker and other third-party software and services. Report those to their own
  projects. How Tako uses or configures them is in scope.
- The applications that people deploy with Tako.
- Social engineering, phishing and physical access.
- Denial of service against our websites and servers, and any other flood of traffic.
- Output of a scanner without a way to use it against Tako.
- Limits that the documentation already describes, such as [what a member can
  reach](https://docs.gettako.dev/guides/security#what-a-member-can-reach) and [what Tako cannot
  protect](https://docs.gettako.dev/guides/security#what-tako-cannot-protect).

If you notice a problem in Tako Pro, gettako.dev or our license server, please report it in the
same way. Do not run tests against our servers: the safe harbor below does not cover them.

## What you can expect

One person maintains Tako. These are targets and not guarantees, and there is no SLA.

- **First reply:** within 7 days. If you hear nothing by then, please send a reminder.
- **Assessment:** within 14 days after that reply, whether we can confirm it and how severe it is.
- **Updates:** at least every 2 weeks until the report is closed.
- **Fix:** the more severe, the sooner. We do not promise a date in advance.
- **Disclosure:** please keep the details private until a fix is released, or until 90 days after
  your report, whichever comes first. If either of us needs another date, we agree on it together. If
  attackers already use the problem, we warn users sooner.
- **Credit:** we name you in the advisory and the release notes, unless you ask us not to.

## Rewards

There is no bug bounty yet, because we do not have a budget for one. We know that good research takes
real work, and we would like to reward it once we can. For now we offer our thanks and credit in the
advisory and the release notes.

## Safe harbor

We consider research in good faith under this policy to be authorized, and we will not take legal
action over it. That means you:

- Test only installations of your own, with accounts and data of your own.
- Avoid harm to the privacy, the data and the services of others.
- Go no further than it takes to show that the problem exists.
- Report it privately and follow the disclosure dates above.

We can only speak for ourselves. Your hosting provider and other third parties have rules of their own.

---

## Security Architecture & Best Practices

Tako is designed with defense-in-depth principles:

### 1. Zero SSH Node Management

- Worker Nodes connect **outbound** to the Master Server via long-lived gRPC bidirectional streams (`StreamTasks`).
- The Master Server does **not** require inbound SSH credentials, private keys, or public IP exposure to Worker Nodes.
- Node enrollment is guarded by single-use, time-limited cryptographic enrollment tokens.
- Agent connections use mutual TLS. The master runs its own certificate authority, each node gets its own certificate, and the agent pins the CA fingerprint.

### 2. Multi-Factor Authentication & Passkeys

- Support for FIDO2/WebAuthn hardware keys and biometric passkeys.
- Time-based One-Time Password (TOTP 2FA) and bcrypt-hashed credentials.
- HTTP-only, `SameSite=Lax` session cookies (`Secure` over HTTPS). Sessions last 24 hours, are stored server-side as a hash of the token, survive restarts and updates, and can be revoked from **Settings**.
- Secrets at rest (environment variable values, registry passwords, webhook secrets, the GitHub App private key and the CA key) are encrypted with AES-256-GCM.

### 3. Docker Isolation & Orchestration

- Master and Agent daemons interact with the Docker Engine via the official Docker Go SDK using the unix socket `/var/run/docker.sock`.
- Containers run on the isolated Docker bridge network `tako-network` by default.
- Dynamic Traefik routing files are written atomically using temporary files and directory fsyncs to prevent race conditions or corrupted configuration loads.

### 4. Reverse Proxy & TLS

- Traefik v3 acts as the edge entrypoint, terminating HTTPS with automated Let's Encrypt certificates (`acme.json` permissions restricted to `600`).
- The API only answers cross-origin requests from the origins in `TAKO_CORS_ORIGINS`; the console reaches it through its own proxy.

### 5. Accepted Advisories

Scanners report advisories for `github.com/docker/docker v28.5.2`, the last release of that module. All of them are in the Docker daemon. The agent uses only the client of the module, and `govulncheck` confirms that it calls none of the affected code (checked on 2026-12-26).

| Advisory                                                                  | Affected part                                     |
| :------------------------------------------------------------------------ | :------------------------------------------------ |
| CVE-2026-33997 (GO-2026-4883)                                             | Plugin privileges in the daemon                   |
| CVE-2026-34040 (GO-2026-4887)                                             | Authorization plugins in the daemon               |
| CVE-2026-42306, CVE-2026-41568, CVE-2026-41567 (GO-2026-5617, 5668, 5746) | `docker cp` in the daemon                         |
| CVE-2026-92542 (GO-2026-7067)                                             | Encrypted Swarm networks; Tako does not use Swarm |
| CVE-2026-92543                                                            | Registry connections of the daemon                |

Its successor for clients, `github.com/moby/moby/client`, is still at v0. Move to it when it reaches v1, or sooner if `govulncheck` reports that the agent calls affected code.

**The Docker Engine of each node still needs these fixes.** CVE-2026-92543 can send registry credentials to an attacker who controls the DNS answers of a node, and Tako pulls private images through that engine. Run Docker Engine 29.8.2 or later on every node:

```bash
docker version --format '{{.Server.Version}}'
```
