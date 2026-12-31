<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/dark.png" />
    <img src="docs/logo/light.png" alt="Tako" width="212" />
  </picture>
</p>

<p align="center"><strong>Ship to every server you own.</strong></p>

<p align="center">
  Tako is a self-hosted deploy platform. Connect a GitHub repository, and Tako
  builds your app, checks that it is healthy and serves it over HTTPS. It runs
  on one Linux server and grows to several, all managed from one console.
</p>

<p align="center">
  <a href="https://github.com/gettako/tako/releases"><img alt="Release" src="https://img.shields.io/github/v/release/gettako/tako?include_prereleases&style=for-the-badge" /></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/gettako/tako?style=for-the-badge" /></a>
  <a href="https://github.com/gettako/tako/actions/workflows/server.yml"><img alt="Server CI" src="https://img.shields.io/github/actions/workflow/status/gettako/tako/server.yml?branch=main&style=for-the-badge&label=server" /></a>
</p>

<p align="center">
  <a href="https://gettako.dev">Website</a> ·
  <a href="https://docs.gettako.dev">Documentation</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

> [!WARNING]
> Tako is pre-1.0. It runs the maintainer's own production services, but
> updates can bring breaking changes. Take a snapshot and read the
> [changelog](CHANGELOG.md) before you update.
>
> Tako stays focused on deployment and fleet operations. It is not a
> super app: no template catalog, no ads, and no unrelated features.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.png" />
    <img src="docs/images/dashboard-light.png" alt="Dashboard of the Tako console with five nodes, their load and the recent activity" width="100%" />
  </picture>
</p>

## What it does

- **Deploys** GitHub repositories, Dockerfiles, Compose stacks and pre-built
  images, on every push if you want.
- **Checks each release** before it gets traffic, and rolls back when the
  check fails.
- **Handles domains and HTTPS** with Traefik and Let's Encrypt, with passwords
  and rate limits where you want them.
- **Shows what is going on:** build and runtime logs, metrics, a web terminal,
  and alerts to Discord, Slack, Telegram, email or a webhook.
- **Keeps your data:** databases with their own volumes and health checks,
  encrypted secrets and backups to S3-compatible storage.
- **Works for a team:** roles, invites, passkeys, 2FA and an audit log.
- **Blocks attacks, if you want it:** [Fugu](https://github.com/gettako/fugu), an
  optional web application firewall. Experimental, on the nightly channel.

## The console

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Every node and what runs on it</strong><br />
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/topology-dark.png" />
        <img src="docs/images/topology-light.png" alt="Topology view: a master connected to its workers, with the services on each node" width="100%" />
      </picture>
    </td>
    <td width="50%" valign="top">
      <strong>Traffic as it arrives</strong><br />
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/live-dark.png" />
        <img src="docs/images/live-light.png" alt="Live page: a world map of the nodes above the access log" width="100%" />
      </picture>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Health of each service</strong><br />
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/service-dark.png" />
        <img src="docs/images/service-light.png" alt="Service page: health per hour and per day, containers and resource use" width="100%" />
      </picture>
    </td>
    <td width="50%" valign="top">
      <strong>Load across the cluster</strong><br />
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/monitor-dark.png" />
        <img src="docs/images/monitor-light.png" alt="Monitor page: CPU, memory, network and storage charts" width="100%" />
      </picture>
    </td>
  </tr>
</table>

<p align="center"><sub>The real console with an invented cluster.</sub></p>

## Why Tako

- **No SSH to your servers.** A small agent on each server connects out to the
  master over mutual TLS. Agent nodes need no inbound management port and can
  sit behind NAT.
- **Nothing extra to operate.** State is one SQLite database. There is no
  PostgreSQL or Redis to run.
- **Fits small servers.** Tako itself used about 90 MiB of RAM at idle on a server
  with 2 vCPU and 2 GB, [measured](https://docs.gettako.dev/resource-usage) on
  29 December 2026.

It uses Docker, not Kubernetes, and has a single master. Read the
[limitations](https://docs.gettako.dev/limitations) and the
[comparison with Coolify and Dokploy](https://docs.gettako.dev/comparison)
before you choose.

## Install

You need a Linux server (x86_64 or arm64) with root access. Ubuntu, Debian,
Rocky Linux and Arch are tested. The installer sets up Docker for you.

```bash
curl -fsSL https://gettako.dev/install.sh | bash
```

It asks for an admin email and password. Save the password; it is shown once. The
console answers only on the server itself until you give it a domain, so the
quickstart starts with a tunnel.

| Port        | Where                    | For                                          |
| :---------- | :----------------------- | :------------------------------------------- |
| `80`, `443` | Nodes that serve traffic | Your apps                                    |
| `50051`     | Master                   | Connections from agents, once you add a node |

Next, follow the [quickstart](https://docs.gettako.dev/quickstart) to deploy
your first app. To add a server, open **Nodes → Connect Node** in the console and
run the command it shows.

Later: [update Tako](https://docs.gettako.dev/guides/upgrading) from the
console, or [uninstall it](https://docs.gettako.dev/guides/uninstall).

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/how-it-works/how-it-works-dark.gif" />
    <img src="docs/assets/how-it-works/how-it-works-light.gif" width="806" alt="Animation: the agent on each node dials out to the master over mTLS, so no SSH is needed. A deploy from the console goes to node 1, which builds the app, passes the health check and switches traffic to the new container. When the master is down, visitors still reach the apps on both nodes through Traefik." />
  </picture>
</p>

<details>
<summary>The same flow as a diagram</summary>

```mermaid
flowchart LR
    Operator["Operator"] -->|HTTPS| Master
    subgraph Master["Master node"]
        Console["Console"] --> Server["Server + SQLite"]
    end
    Server <-->|"gRPC (mTLS), dialed out by the agent"| A1["Agent"]
    Server <-->|"gRPC (mTLS)"| A2["Agent"]
    A1 --> D1["Docker + Traefik"]
    A2 --> D2["Docker + Traefik"]
```

</details>

The master holds the state and the console. Each node runs its own containers
and its own Traefik, so apps on the other nodes keep serving when the master is
down. More in the [architecture guide](https://docs.gettako.dev/architecture).

## Help and contributing

- Questions: [SUPPORT.md](SUPPORT.md)
- Security problems: report them privately, see [SECURITY.md](SECURITY.md)
- Code: [CONTRIBUTING.md](CONTRIBUTING.md) covers the setup, the repository
  layout and what CI checks.
- We follow a [Code of Conduct](CODE_OF_CONDUCT.md).

If Tako saves you time, consider
[sponsoring the maintainer](https://github.com/sponsors/supianidz).

## License

[Apache 2.0](LICENSE). The Tako name and logo are not covered by the license.
