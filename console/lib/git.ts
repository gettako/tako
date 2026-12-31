import { isHttpUrl } from "@/lib/validation"

const SCP_SSH_REPO_RE =
  /^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._/-]+(?:\.git)?$/
const SSH_URL_RE = /^ssh:\/\/[^\s/$.?#].[^\s]*$/i
const HOST_SHORTHAND_RE =
  /^(?:github\.com|gitlab\.com|bitbucket\.org|[a-z0-9-]+(?:\.[a-z0-9-]+)+)\/[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+(?:\.git)?\/?$/i
const BARE_OWNER_REPO_RE = /^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+(?:\.git)?$/

/**
 * Builds a full HTTPS clone URL for a GitHub owner/repository pair.
 */
export function buildGitHubCloneUrl(owner: string, repo: string): string {
  const cleanOwner = owner.trim().replace(/^\/+|\/+$/g, "")
  const cleanRepo = repo
    .trim()
    .replace(/^\/+|\/+$/g, "")
    .replace(/\.git$/i, "")
  if (!cleanOwner || !cleanRepo) return ""
  return `https://github.com/${cleanOwner}/${cleanRepo}.git`
}

/**
 * Normalizes shorthand git references (e.g. `github.com/owner/repo` or `owner/repo`)
 * into full HTTPS `.git` clone URLs while preserving explicit `https://`, `http://`,
 * `ssh://`, and `git@host:path` URLs untouched.
 */
export function normalizeRepositoryUrl(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ""

  if (
    /^https?:\/\//i.test(trimmed) ||
    /^ssh:\/\//i.test(trimmed) ||
    SCP_SSH_REPO_RE.test(trimmed)
  ) {
    return trimmed
  }

  if (HOST_SHORTHAND_RE.test(trimmed)) {
    const cleaned = trimmed.replace(/\/+$/, "")
    return cleaned.endsWith(".git")
      ? `https://${cleaned}`
      : `https://${cleaned}.git`
  }

  if (BARE_OWNER_REPO_RE.test(trimmed)) {
    const cleaned = trimmed.replace(/\.git$/i, "")
    return `https://github.com/${cleaned}.git`
  }

  return trimmed
}

/**
 * Validates public or private Git repository URLs across any Git host
 * (`https://`, `http://`, `ssh://`, or SCP-style `git@host:owner/repo.git`).
 */
export function isValidGitRepositoryUrl(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed) return false
  return (
    isHttpUrl(trimmed) ||
    SSH_URL_RE.test(trimmed) ||
    SCP_SSH_REPO_RE.test(trimmed)
  )
}

type StoredRecord = Record<string, unknown>

/**
 * Keeps only GitHub App connections and the repositories that belong to them.
 * Token-based connections were never validated, so any that an older console
 * saved are dropped along with the repositories attached to them.
 */
export function keepGitHubAppConnections(
  providers: StoredRecord[],
  repos: StoredRecord[]
): { providers: StoredRecord[]; repos: StoredRecord[] } {
  const isApp = (provider: StoredRecord) =>
    provider.authMethod === "github_app" || provider.authMethod === "app"
  const dropped = new Set(
    providers.filter((p) => !isApp(p)).map((p) => String(p.id))
  )
  return {
    providers: providers.filter(isApp),
    repos: repos.filter((repo) => !dropped.has(String(repo.providerId))),
  }
}

/** Whether git reaches the repository over SSH, which needs a deploy key. */
export function isSshRepository(url: string): boolean {
  return /^ssh:\/\//i.test(url.trim()) || SCP_SSH_REPO_RE.test(url.trim())
}
