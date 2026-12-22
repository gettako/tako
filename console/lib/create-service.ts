import { SERVICE_TYPE } from "@/types/platform"
import type {
  PortMapping,
  ServiceType,
  ServiceVolume,
  SyncedGitRepo,
} from "@/types/platform"

export type SourceMode = "github" | "public_url" | "template"
export interface EnvVarRow {
  key: string
  value: string
}

// Everything the Create Service dialog edits, kept in one object so the
// sections can share it without a prop per field.
export interface CreateServiceForm {
  type: ServiceType
  name: string
  slug: string
  sourceMode: SourceMode
  selectedAccount: string
  selectedRepo: string
  gitBranch: string
  publicGitUrl: string
  dockerImage: string
  selectedComposeTemplate: string
  composeYaml: string
  domainsInput: string
  targetNode: string
  cpuLimit: number
  memoryLimitMb: number
  hostPort: string
  containerPort: string
  extraPortMappings: PortMapping[]
  publishToHost: boolean
  replicas: number
  envVars: EnvVarRow[]
  volumes: ServiceVolume[]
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

export function sourceModesFor(type: ServiceType): SourceMode[] {
  if (type === SERVICE_TYPE.IMAGE) return []
  if (type === SERVICE_TYPE.COMPOSE) return ["github", "public_url", "template"]
  return ["github", "public_url"]
}

// Stack templates only exist for Compose; any other type falls back to GitHub.
export function sourceModeForType(
  mode: SourceMode,
  type: ServiceType
): SourceMode {
  const allowed = sourceModesFor(type)
  return allowed.length === 0 || allowed.includes(mode) ? mode : "github"
}

// Fields that live inside the collapsed Advanced section.
// Reservation/restart/description names stay listed for schema errors even
// though the dialog no longer edits them.
const ADVANCED_FIELDS = new Set([
  "targetNode",
  "cpuLimit",
  "cpuReservation",
  "memoryLimitMb",
  "memoryReservationMb",
  "hostPort",
  "containerPort",
  "replicas",
  "restartPolicy",
  "description",
])

export function isAdvancedField(key: string): boolean {
  return ADVANCED_FIELDS.has(key) || key.startsWith("envVars")
}

// Advanced starts folded, so a failed check inside it has to open it or the
// operator never sees why Deploy did nothing.
export function advancedHasProblem(
  errors: Record<string, string>,
  blockingMessages: (string | null)[] = []
): boolean {
  return (
    Object.keys(errors).some(isAdvancedField) ||
    blockingMessages.some((message) => Boolean(message))
  )
}

export function formatMemory(mb: number): string {
  if (mb < 1024) return `${mb} MB`
  const gb = mb / 1024
  return `${Number.isInteger(gb) ? gb : gb.toFixed(1)} GB`
}

function count(n: number, singular: string, plural = `${singular}s`) {
  return `${n} ${n === 1 ? singular : plural}`
}

// One line under the Advanced header, so folded settings are never hidden.
export function advancedSummary(
  form: Pick<
    CreateServiceForm,
    | "type"
    | "cpuLimit"
    | "memoryLimitMb"
    | "containerPort"
    | "replicas"
    | "envVars"
    | "volumes"
    | "extraPortMappings"
  >
): string {
  const compose = form.type === SERVICE_TYPE.COMPOSE
  const parts = [
    ...(compose
      ? []
      : [`${form.cpuLimit} vCPU`, formatMemory(form.memoryLimitMb)]),
    `port ${form.containerPort || "-"}`,
  ]
  if (!compose && form.replicas > 1) parts.push(count(form.replicas, "replica"))
  const env = form.envVars.filter((row) => row.key.trim()).length
  if (env > 0) parts.push(count(env, "env var"))
  if (form.volumes.length > 0) parts.push(count(form.volumes.length, "volume"))
  if (form.extraPortMappings.length > 0) {
    parts.push(count(form.extraPortMappings.length, "extra port"))
  }
  return parts.join(" · ")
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
