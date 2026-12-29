# Contributing to Tako

Thank you for your interest in contributing to Tako.

Tako is an open-source, self-hosted deployment platform built with Go, Next.js, Docker, gRPC, and Traefik v3.

---

## Code of Conduct

Be constructive, respectful, and collaborative across all issues, pull requests, and discussions. See the [Code of Conduct](CODE_OF_CONDUCT.md).

---

## Repository Structure

```
gettako/
├── agent/        # Node daemon in Go (Docker Engine SDK, gRPC client, host telemetry)
├── api/          # OpenAPI 3.1 specification (openapi.yaml) & Protocol Buffers (proto/)
├── console/      # Next.js 16 dashboard (React 19, Tailwind CSS v4)
├── deploy/       # Compose definitions (server/agent) and Traefik configuration
├── docs/         # Documentation site (Mintlify): guides, architecture, docs.json and its own openapi.yaml
├── server/       # Master orchestrator in Go (Chi HTTP router, SQLite WAL, gRPC server)
├── .agents/      # Skills for AI coding agents (see AGENTS.md)
├── .github/      # CI workflows (agent, console, server, docs)
├── install.sh    # Universal installer script for Master Server and Worker Agent
├── CHANGELOG.md  # User-facing changes, under "Unreleased" until a release
└── TESTING.md    # Manual testing checklist
```

Documentation changes go in `docs/` (pages are `.mdx`; navigation is `docs/docs.json`). CI runs `mintlify validate` and a broken-links check on them.

---

## Prerequisites

- **Go**: Version 1.27+ (see `go.mod`)
- **Bun**: for the console (package manager and test runner)
- **Docker**: Version 24+ & Docker Compose v2
- **Protocol Buffer Tools** (_only needed when modifying `.proto`_):
  - `protoc`
  - `protoc-gen-go` (`go install google.golang.org/protobuf/cmd/protoc-gen-go@latest`)
  - `protoc-gen-go-grpc` (`go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest`)

---

## Local Development Setup

With [Rune](https://github.com/octopyid/rune) 1.6 or later, the commands below have short names, from any folder of the repository. It is optional.

```bash
rune               # list all tasks
rune dev:console   # also dev:server and dev:agent, each in its own terminal
rune build
rune check         # lint, types and format
rune test          # test:e2e for the browser tests
```

### 1. Clone the Repository

```bash
git clone https://github.com/gettako/tako.git
cd tako
```

### 2. Run Master Server

```bash
cd server
cp .env.example .env   # then set TAKO_AUTH_SECRET and TAKO_INITIAL_ADMIN_PASSWORD
set -a; . ./.env; set +a
go run ./cmd/server
```

- REST API & SSE Hub listen on port `8080`.
- gRPC Orchestrator listens on port `50051`.

### 3. Run Node Agent

In a separate terminal:

```bash
cd agent
cp .env.example .env
go run ./cmd/agent
```

### 4. Run Web Console

In a separate terminal:

```bash
cd console
bun install
bun run dev
```

Open [http://localhost:3000](http://localhost:3000) to view the console.

### 5. Compile Protocol Buffers (When Modifying `.proto`)

```bash
cd api/proto
protoc -I . --go_out=gen/go --go_opt=paths=source_relative \
       --go-grpc_out=gen/go --go-grpc_opt=paths=source_relative \
       tako/v1/*.proto
```

The generated files under `gen/go` are committed. Keep the `protoc` version line in their headers unchanged so a regeneration does not show up as a diff.

### 6. Validate OpenAPI Specification & Endpoints

When modifying API routes in `server/internal/api/`, document them in `docs/openapi.yaml` (`api/openapi.yaml` is a symlink to it, so there is one file to edit), then check coverage:

```bash
# Verify all endpoints are documented
cd server
go test -v -run TestAllServerEndpointsDocumentedInOpenAPI ./internal/api/...
```

### 7. Audit Dependencies

Libraries, tools and base images track the latest stable release and are pinned to an exact version (Bun packages in `bun.lock`). Keeping an older version needs a reason, written next to the pin.

```bash
./scripts/audit-deps.sh
```

It scans the Go modules with `govulncheck` and the console with `bun audit`, then lists every pin that is behind. It exits 1 when there is something to do. The **Dependency Audit** workflow runs it on the first day of each month; run it before a release too.

---

## Coding Standards

### Go (`server/` and `agent/`)

- Format code with standard `gofmt` or `goimports`.
- Do not ignore errors. Wrap errors with clear context using `fmt.Errorf("action description: %w", err)`.
- Use Go concurrency primitives (`sync.Mutex`, channels, `context.Context`) cleanly without leaking goroutines.
- Write unit tests for new logic (`*_test.go`).

### TypeScript & React (`console/`)

- Format with `bun run format` (oxfmt); `bun run format:check` must pass.
- Strictly type props, API responses, and hooks. Avoid `any`.
- Keep components focused and reusable.
- Use Tailwind CSS v4 utilities according to the design system palette.
- Verify components render cleanly in dark and light modes.

### Documentation (`README.md`, `docs/`, `CHANGELOG.md`)

- Keep documentation synchronized with active codebase implementations.
- Add a line to `CHANGELOG.md` under **Unreleased** for anything a user or operator would notice.
- Write documentation in clear English.
- Avoid promotional fluff, empty buzzwords, and unsubstantiated claims.

---

## Git Commit Guidelines

We use [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <short description in imperative mood>

[optional body]

[optional footer]
```

### Types:

- `feat`: A new feature
- `fix`: A bug fix
- `docs`: Documentation updates
- `style`: Formatting only, no behavior change
- `refactor`: Code change that neither fixes a bug nor adds a feature
- `perf`: Performance improvement
- `test`: Adding or correcting tests
- `chore`: Tooling, build pipeline, or dependency updates

---

## Submitting a Pull Request

1. Create a feature branch:
   ```bash
   git checkout -b feat/your-feature-name
   ```
2. Verify all tests pass locally:
   ```bash
   # Server tests and OpenAPI endpoint coverage
   cd server && go test -v ./...

   # Agent tests
   cd ../agent && go test -v ./...

   # Console: lint, typecheck, tests, format and build (the same as CI)
   cd ../console && bun run lint && bun run typecheck && bun test \
     && bun run format:check && bun run build
   ```
3. Commit your changes using conventional commit messages.
4. Push your branch and open a Pull Request against `main`: one issue per pull request. Keep history linear: we squash each pull request into one commit, or rebase it when its commits are worth keeping. We do not use merge commits.
