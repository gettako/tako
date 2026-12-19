import {
  NODE_ROLE,
  NODE_STATUS,
  type ClusterNode,
  type ServiceDomain,
} from "@/types/platform"
import { isPrivateIp } from "@/lib/ip"

export function resolveClusterDnsTargetIp(
  nodes: Pick<ClusterNode, "role" | "status" | "publicIp" | "ipAddress">[]
): string {
  const isUsableIp = (ip?: string): ip is string => {
    const clean = (ip || "").trim()
    return Boolean(
      clean && clean !== "127.0.0.1" && clean !== "::1" && clean !== "0.0.0.0"
    )
  }

  const onlineLeader = nodes.find(
    (n) => n.role === NODE_ROLE.MASTER && n.status === NODE_STATUS.ONLINE
  )
  if (
    isUsableIp(onlineLeader?.publicIp) &&
    !isPrivateIp(onlineLeader.publicIp)
  ) {
    return onlineLeader.publicIp.trim()
  }

  const onlinePublic = nodes.find(
    (n) =>
      n.status === NODE_STATUS.ONLINE &&
      isUsableIp(n.publicIp) &&
      !isPrivateIp(n.publicIp)
  )
  if (onlinePublic?.publicIp) return onlinePublic.publicIp.trim()

  const anyPublic = nodes.find(
    (n) => isUsableIp(n.publicIp) && !isPrivateIp(n.publicIp)
  )
  if (anyPublic?.publicIp) return anyPublic.publicIp.trim()

  if (isUsableIp(onlineLeader?.publicIp)) return onlineLeader.publicIp.trim()
  if (isUsableIp(onlineLeader?.ipAddress)) return onlineLeader.ipAddress.trim()

  const anyLeader = nodes.find((n) => n.role === NODE_ROLE.MASTER)
  if (isUsableIp(anyLeader?.publicIp)) return anyLeader.publicIp.trim()
  if (isUsableIp(anyLeader?.ipAddress)) return anyLeader.ipAddress.trim()

  const firstUsable = nodes.find(
    (n) => isUsableIp(n.publicIp) || isUsableIp(n.ipAddress)
  )
  return (firstUsable?.publicIp || firstUsable?.ipAddress || "").trim()
}

export function normalizePath(path?: string): string {
  const value = (path || "").trim()
  if (!value || value === "/") return "/"
  return `/${value.replace(/^\/+|\/+$/g, "")}`
}

export function normalizeHost(value: string): string {
  const trimmed = value.trim().toLowerCase()
  if (!trimmed) return ""

  const candidate = trimmed.includes("://") ? trimmed : `https://${trimmed}`

  try {
    return new URL(candidate).host
  } catch {
    return trimmed.replace(/^https?:\/\//, "").replace(/\/.*$/, "")
  }
}

export function domainUrl(
  domain: Pick<ServiceDomain, "domain" | "path" | "https">
): string {
  const secure = domain.https ?? true
  const path = normalizePath(domain.path)
  return `${secure ? "https" : "http"}://${domain.domain}${path === "/" ? "" : path}`
}

export function domainInternalPath(
  domain: Pick<ServiceDomain, "internalPath">
): string {
  return normalizePath(domain.internalPath)
}

export function domainEntryPoint(
  domain: Pick<ServiceDomain, "entryPoint">
): string {
  return domain.entryPoint?.trim() || "unset"
}

export function describeDomainDns(
  domain: string,
  dns: { status: string; resolvedIps: string[]; record?: string }
): string {
  const record = dns.record ? ` Create ${dns.record}.` : ""
  switch (dns.status) {
    case "resolves_here":
      return `${domain} resolves to this node.`
    case "resolves_elsewhere":
      return `${domain} resolves to ${dns.resolvedIps.join(", ")}, not this node.${record}`
    default:
      return `${domain} does not resolve yet.${record}`
  }
}
