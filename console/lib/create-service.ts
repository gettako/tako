import type { ServiceType, SyncedGitRepo } from "@/types/platform"

export type SourceMode = "github" | "public_url"

// What the Create Service dialog asks for: only what a service cannot exist
// without. Everything else is set on its detail page before the first deploy.
export interface CreateServiceForm {
  type: ServiceType
  name: string
  sourceMode: SourceMode
  selectedAccount: string
  selectedRepo: string
  gitBranch: string
  publicGitUrl: string
  dockerImage: string
  upstream: string
  domain: string
  targetNode: string
}

export function slugify(value: string): string {
  return value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "")
}

// The first registered node, or "" so validation asks for one. A made-up id
// would be rejected by the server.
export function defaultTargetNode(
  nodes: { id: string; draining?: boolean }[]
): string {
  return nodes.find((n) => !n.draining)?.id ?? ""
}

// Accounts and repositories come from the connected GitHub App's synced list.
export interface GitHubAccountGroup {
  username: string
  type: "org" | "user"
  repos: { name: string; defaultBranch: string; isPrivate: boolean }[]
}

export function groupReposByAccount(
  repos: SyncedGitRepo[]
): GitHubAccountGroup[] {
  const groups = new Map<string, GitHubAccountGroup>()
  for (const repo of repos) {
    const username = repo.account || repo.fullName.split("/")[0]
    if (!username || !repo.name) continue
    let group = groups.get(username)
    if (!group) {
      group = {
        username,
        type: repo.accountType === "Organization" ? "org" : "user",
        repos: [],
      }
      groups.set(username, group)
    }
    group.repos.push({
      name: repo.name,
      defaultBranch: repo.defaultBranch,
      isPrivate: repo.isPrivate,
    })
  }
  return [...groups.values()]
}
