import { withDeployDrain } from "@/lib/drain"
import { apiDelete, apiGet, apiPost, apiPut } from "@/lib/api"
import type { ClusterDomainConfig } from "@/types/platform"

export interface TraefikConfigFileMeta {
  name: string
  path: string
  size: number
  updatedAt: string
  isCustom: boolean
  type: string
}

export interface TraefikConfigFileFull extends TraefikConfigFileMeta {
  content: string
}

export interface VerifyDomainResult {
  ok: boolean
  message: string
}

export const NEW_FILE_STARTER_TEMPLATE = `# Dynamic routing configuration for service
http:
  routers:
    my-service-router:
      rule: "Host(\`example.com\`)"
      entryPoints:
        - websecure
      priority: 100
      tls:
        certResolver: letsencrypt
      service: my-service-backend

  services:
    my-service-backend:
      loadBalancer:
        servers:
          - url: "http://tako-app-my-service:8080"
`

export async function getDomainConfig(): Promise<ClusterDomainConfig> {
  const raw = await apiGet<Record<string, unknown>>("/settings")
  const domain = (raw.domain_settings || {}) as Record<string, unknown>
  const stored =
    raw.platform_settings && typeof raw.platform_settings === "object"
      ? (raw.platform_settings as Record<string, unknown>)
      : {}

  return {
    domain: String(domain.domain || stored.clusterDomain || ""),
    sslActive: Boolean(domain.sslActive),
    sslAutoRenew:
      domain.sslAutoRenew !== undefined ? Boolean(domain.sslAutoRenew) : true,
    dnsProvider:
      (domain.dnsProvider as "http01" | "cloudflare") ||
      (stored.dnsProvider as "http01" | "cloudflare") ||
      "http01",
    cloudflareApiToken: String(domain.cloudflareApiToken || ""),
    customDnsIp: String(domain.customDnsIp || ""),
    sslStatus:
      (domain.sslStatus as ClusterDomainConfig["sslStatus"]) || "pending_dns",
    sslIssuer: domain.sslIssuer ? String(domain.sslIssuer) : undefined,
    sslExpiresAt: domain.sslExpiresAt ? String(domain.sslExpiresAt) : undefined,
    sslProblem: domain.sslProblem ? String(domain.sslProblem) : undefined,
    dnsVerified: Boolean(domain.dnsVerified),
  }
}

export async function updateDomainConfig(
  config: Partial<ClusterDomainConfig>
): Promise<void> {
  await apiPut("/settings/domain_settings", { value: config })
}

export async function verifyDomain(
  domain: string,
  expectedIp?: string
): Promise<VerifyDomainResult> {
  try {
    const res = await apiPost<{
      ok?: boolean
      dnsVerified?: boolean
      message?: string
      sslProblem?: string
    }>("/settings/domain/verify", { domain, expectedIp })
    const ok = res.ok ?? res.dnsVerified ?? false
    return {
      ok: ok && !res.sslProblem,
      message:
        res.message ||
        (ok
          ? `DNS A-Record verified successfully for ${domain}`
          : `DNS for ${domain} is not verified.`),
    }
  } catch (err) {
    return {
      ok: false,
      message:
        err instanceof Error
          ? err.message
          : "Domain verification failed. Check DNS propagation.",
    }
  }
}

export async function getNodeTraefikFiles(
  nodeId: string
): Promise<TraefikConfigFileMeta[]> {
  return apiGet<TraefikConfigFileMeta[]>(`/nodes/${nodeId}/traefik/files`)
}

export async function getNodeTraefikFile(
  nodeId: string,
  fileName: string
): Promise<TraefikConfigFileFull> {
  return apiGet<TraefikConfigFileFull>(
    `/nodes/${nodeId}/traefik/files/${encodeURIComponent(fileName)}`
  )
}

export async function saveNodeTraefikFile(
  nodeId: string,
  fileName: string,
  content: string
): Promise<void> {
  await apiPut(
    `/nodes/${nodeId}/traefik/files/${encodeURIComponent(fileName)}`,
    { content }
  )
}

export async function deleteNodeTraefikFile(
  nodeId: string,
  fileName: string
): Promise<void> {
  await apiDelete(
    `/nodes/${nodeId}/traefik/files/${encodeURIComponent(fileName)}`
  )
}

/** Restarts Traefik on the node so it reads traefik.yml again; fails when Traefik does not keep running. */
export async function reloadNodeTraefik(nodeId: string): Promise<void> {
  await apiPost(`/nodes/${nodeId}/traefik/reload`, {})
}

export interface TraefikAccessLogNode {
  id: string
  name: string
  result: "changed" | "unchanged" | "offline" | "failed"
  error?: string
}

export interface TraefikAccessLog {
  enabled: boolean
  /** Only in the answer to a change: what it did on each node. */
  nodes?: TraefikAccessLogNode[]
}

export async function getTraefikAccessLog(): Promise<TraefikAccessLog> {
  return apiGet<TraefikAccessLog>("/traefik/access-log")
}

export async function setTraefikAccessLog(
  enabled: boolean
): Promise<TraefikAccessLog> {
  return apiPut<TraefikAccessLog>("/traefik/access-log", { enabled })
}

export interface BehindCloudflareNode {
  id: string
  name: string
  result: "done" | "waiting" | "offline" | "failed"
  error?: string
}

export interface BehindCloudflare {
  enabled: boolean
  /** This Tako knows other networks of Cloudflare than the nodes trust. */
  outdated: boolean
  applying: boolean
  nodes: BehindCloudflareNode[]
}

export async function getBehindCloudflare(): Promise<BehindCloudflare> {
  return apiGet<BehindCloudflare>("/traefik/cloudflare")
}

/** Answers before the nodes have it. Read it again to follow them. */
export async function setBehindCloudflare(
  enabled: boolean
): Promise<BehindCloudflare> {
  return apiPut<BehindCloudflare>("/traefik/cloudflare", { enabled })
}

export async function upgradeNodeTraefik(nodeId: string): Promise<void> {
  await withDeployDrain((force) =>
    apiPost(`/nodes/${nodeId}/traefik/upgrade${force ? "?force=true" : ""}`, {})
  )
}

export interface NodeTraefikVersion {
  current: string
  pinned: string
}

/** The Traefik tag the node runs and the tag this release pins; empty when the agent is offline. */
export async function getNodeTraefikVersion(
  nodeId: string
): Promise<NodeTraefikVersion> {
  return apiGet<NodeTraefikVersion>(`/nodes/${nodeId}/traefik/version`)
}
