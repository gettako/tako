<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/dark.png" />
    <img src="docs/logo/light.png" alt="TAKO" width="212" />
  </picture>
</p>

<h1 align="center">Ship to every server you own.</h1>

<p align="center">
  A self-hosted deploy platform. Push to GitHub and TAKO builds your
  Dockerfile, health-checks the release and routes your domain over HTTPS —
  on your VPSes, under your control.
</p>

<p align="center">
  <a href="https://gettako.dev">Website</a> ·
  <a href="https://docs.gettako.dev">Documentation</a> ·
  <a href="LICENSE">Apache 2.0</a>
</p>

<p align="center">
  <img src="docs/dashboard-laptop.png" alt="TAKO console dashboard" width="880" />
</p>

Unlike most self-hosted PaaS tools, TAKO never manages your servers over
SSH. A small Go agent on each server dials out to the master over gRPC, so
workers open no inbound management ports and can sit behind NAT or a
strict firewall. State lives in embedded SQLite — no PostgreSQL or Redis
to run alongside it.

## Quick start

On a Linux server (x86_64 or arm64) with root access:

```bash
curl -fsSL https://gettako.dev/install.sh | bash
```

The installer sets up Docker, Traefik, the control plane and the console,
then prints the console URL and your first-login credentials.

Add more servers from **Nodes → Add Node** in the console, or directly:

```bash
curl -fsSL https://gettako.dev/install.sh | bash -s -- --agent \
  --token <TOKEN> --master <MASTER_IP>:50051
```

## Features

- Deploy from Git, a Dockerfile, a Compose stack or a pre-built image
- Health-checked releases with automatic rollback
- Automatic HTTPS via Traefik + Let's Encrypt
- Live build and runtime logs
- Encrypted environment variables
- Cron jobs, background workers, databases and S3 snapshots
- Node metrics, audit log, alerts (Discord, Slack, email, Telegram)
- Roles, invite links, passkeys, 2FA and a web terminal

## Status

TAKO is early and actively developed. It runs real workloads in
production, but expect breaking changes and back up before upgrading.
It is a single-master system (SQLite) and deliberately not Kubernetes —
see [limitations](https://docs.gettako.dev/limitations) for the honest
trade-offs.

## Development

The repo holds the Go control plane (`server/`), the Go worker agent
(`agent/`), the Next.js console (`console/`), protobuf contracts (`api/`)
and deployment stacks (`deploy/`). See
[CONTRIBUTING.md](CONTRIBUTING.md) to run it locally, and
[SECURITY.md](SECURITY.md) to report vulnerabilities.

## License

[Apache 2.0](LICENSE). The TAKO name and logo are trademarks of Octopy.
