# Security Policy

The Tako team takes the security and integrity of our self-hosted PaaS platform, user data, and infrastructure very seriously. We appreciate the efforts of security researchers and community members who identify and responsibly report vulnerabilities.

---

## Supported Versions

Tako is pre-1.0. Only the latest release and the current `main` branch receive security fixes; there are no backports.

| Version              | Supported          |
| -------------------- | ------------------ |
| Latest `0.x` release | :white_check_mark: |
| `main`               | :white_check_mark: |
| Older releases       | :x:                |

Operators running Tako in production should update regularly (**Settings → Update Platform** in the console) and take a snapshot first.

---

## Reporting a Vulnerability

If you discover a security vulnerability in Tako, **please do not open a public GitHub issue, pull request, or discussion**.

Instead, please report the vulnerability privately through one of the following channels:

1. **GitHub Security Advisory (Preferred)**:
   - Go to the repository's **Security** tab.
   - Click on **Advisories** and select **Report a vulnerability**.
   - Fill in the details of the issue and submit.

2. **Security Email**:
   - Send an email to **[security@octopy.dev](mailto:security@octopy.dev)**.

### What to Include in Your Report

To help us triage and investigate the issue quickly, please include:

- A clear description of the vulnerability and its potential impact.
- Step-by-step reproduction instructions or a minimal Proof of Concept (PoC).
- The affected component (`server`, `agent`, `console`, or `deploy`).
- The Tako version or commit hash where the vulnerability was identified.
- Any suggested mitigations or patches (if available).

### Response SLA & Disclosure Timeline

- **Initial Acknowledgement**: Within **48 hours** of receiving the report.
- **Triage & Assessment**: Within **5 business days**, we will confirm the finding, assign a severity rating, and keep you informed.
- **Fix & Advisory Release**: We aim to release a patch and coordinated security advisory within **30 days** of triage.
- **Public Disclosure**: We practice **Coordinated Vulnerability Disclosure (CVD)**. We request that you refrain from publicly discussing or disclosing the vulnerability until a patch has been released.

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

---

## Safe Harbor

We consider security research conducted in good faith under this policy to be authorized. We will not pursue legal action against researchers who:

- Make a good faith effort to avoid privacy violations, destruction of data, and service interruptions.
- Only interact with test environments or accounts they own.
- Do not exploit a vulnerability beyond what is needed to prove its existence.
- Adhere to the responsible disclosure process outlined above.

Thank you for helping keep Tako and its users safe!
