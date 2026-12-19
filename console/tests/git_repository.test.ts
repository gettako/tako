import { afterEach, describe, expect, it, mock } from "bun:test"

import {
  buildGitHubCloneUrl,
  isValidGitRepositoryUrl,
  keepGitHubAppConnections,
  normalizeRepositoryUrl,
} from "../lib/git"
import { createService } from "../services/services.service"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("git repository URL helpers (#12)", () => {
  it("builds full HTTPS .git clone URL for GitHub owner/repo", () => {
    expect(buildGitHubCloneUrl("gettako", "tako-edge-proxy")).toBe(
      "https://github.com/gettako/tako-edge-proxy.git"
    )
    expect(buildGitHubCloneUrl(" gettako ", "demo.git")).toBe(
      "https://github.com/gettako/demo.git"
    )
  })

  it("normalizes shorthand github.com and owner/repo references to full https .git URLs", () => {
    expect(normalizeRepositoryUrl("github.com/owner/repo")).toBe(
      "https://github.com/owner/repo.git"
    )
    expect(normalizeRepositoryUrl("gitlab.com/team/app")).toBe(
      "https://gitlab.com/team/app.git"
    )
    expect(normalizeRepositoryUrl("owner/repo")).toBe(
      "https://github.com/owner/repo.git"
    )
  })

  it("preserves explicit https, http, ssh, and git@ URLs across any host", () => {
    const urls = [
      "https://github.com/supianidz/tako-demo-verify",
      "https://gitlab.example.com/org/service.git",
      "http://gitea.local:3000/team/app.git",
      "ssh://git@git.example.com:2222/team/app.git",
      "git@github.com:gettako/tako.git",
      "git@codeberg.org:org/repo.git",
    ]
    for (const url of urls) {
      expect(normalizeRepositoryUrl(url)).toBe(url)
      expect(isValidGitRepositoryUrl(url)).toBe(true)
    }
  })

  it("rejects empty or invalid repository URLs", () => {
    expect(isValidGitRepositoryUrl("")).toBe(false)
    expect(isValidGitRepositoryUrl("not a url")).toBe(false)
    expect(isValidGitRepositoryUrl("ftp://example.com/repo.git")).toBe(false)
  })
})

describe("createService repository normalization (#12)", () => {
  it("sends full https://github.com/owner/repo.git in POST /api/v1/services payload", async () => {
    let capturedBody: Record<string, unknown> = {}
    globalThis.fetch = mock(
      async (_input: RequestInfo | URL, init?: RequestInit) => {
        capturedBody = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >
        return new Response(
          JSON.stringify({
            id: "srv-1",
            projectId: "proj-1",
            nodeId: "node-1",
            name: "demo",
            slug: "demo",
            type: "dockerfile",
            status: "stopped",
            repository: capturedBody.repository,
            branch: "main",
            ports: [8080],
            domains: [],
            publishToHost: false,
            autoRollbackEnabled: true,
            replicas: 1,
            limits: { cpuCores: 1, memoryMb: 512, swapMb: 512 },
            maintenanceMode: false,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }),
          { status: 201, headers: { "content-type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    await createService({
      projectId: "proj-1",
      nodeId: "node-1",
      name: "demo",
      slug: "demo",
      type: "dockerfile",
      repository: buildGitHubCloneUrl("octocat", "hello-world"),
      branch: "main",
      dockerfile: "",
      image: "",
      composeFile: "",
      ports: [8080],
      domains: [],
      environmentVars: {},
      publishToHost: false,
      limits: { cpuCores: 1, memoryMb: 512 },
      replicas: 1,
    })

    expect(capturedBody?.repository).toBe(
      "https://github.com/octocat/hello-world.git"
    )
  })
})

describe("git connections (#148)", () => {
  it("drops token connections and their repositories, keeps GitHub App ones", () => {
    const { providers, repos } = keepGitHubAppConnections(
      [
        { id: "git-gh-gettako", authMethod: "github_app" },
        { id: "git-github-abc", authMethod: "pat" },
        { id: "git-gitlab-def", authMethod: "pat" },
      ],
      [
        { id: "r1", providerId: "git-gh-gettako" },
        { id: "r2", providerId: "git-github-abc" },
        { id: "r3", providerId: "git-gitlab-def" },
        { id: "r4", providerId: "git-github-app" },
      ]
    )
    expect(providers.map((p) => p.id)).toEqual(["git-gh-gettako"])
    expect(repos.map((r) => r.id)).toEqual(["r1", "r4"])
  })

  it("returns nothing when there are no connections", () => {
    expect(keepGitHubAppConnections([], [])).toEqual({
      providers: [],
      repos: [],
    })
  })
})
