import type { ApiService, ApiServicePortMapping } from "@/lib/api"
import { isValidIpv4 } from "@/lib/validation"
import type { PortMapping } from "@/types/platform"

function isValidHostIp(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed) return true
  if (isValidIpv4(trimmed)) return true
  // Basic IPv6 literal check (e.g. ::1, ::, fe80::1)
  return /^[0-9a-fA-F:]+$/.test(trimmed) && trimmed.includes(":")
}

export function validatePortMapping(
  mapping: PortMapping,
  existing: PortMapping[] = []
): string | null {
  if (
    !Number.isInteger(mapping.host) ||
    mapping.host < 1 ||
    mapping.host > 65535
  ) {
    return "Host port must be between 1 and 65535."
  }
  if (
    !Number.isInteger(mapping.container) ||
    mapping.container < 1 ||
    mapping.container > 65535
  ) {
    return "Container port must be between 1 and 65535."
  }
  if (mapping.protocol !== "tcp" && mapping.protocol !== "udp") {
    return "Protocol must be tcp or udp."
  }
  if (mapping.hostIp && !isValidHostIp(mapping.hostIp)) {
    return "Host IP must be a valid IPv4 or IPv6 address."
  }

  const key = `${mapping.hostIp?.trim() || "0.0.0.0"}:${mapping.host}/${mapping.protocol}`
  for (const item of existing) {
    const existingKey = `${item.hostIp?.trim() || "0.0.0.0"}:${item.host}/${item.protocol}`
    if (existingKey === key) {
      return `Duplicate port binding for ${key}.`
    }
  }
  return null
}

export function toApiPortMappings(
  mappings?: PortMapping[] | null
): ApiServicePortMapping[] {
  if (!Array.isArray(mappings)) return []
  return mappings
    .filter(
      (pm) =>
        Number.isInteger(pm.host) &&
        pm.host >= 1 &&
        pm.host <= 65535 &&
        Number.isInteger(pm.container) &&
        pm.container >= 1 &&
        pm.container <= 65535
    )
    .map((pm) => {
      const protocol = pm.protocol === "udp" ? "udp" : "tcp"
      const hostIp = pm.hostIp?.trim()
      return {
        hostPort: pm.host,
        containerPort: pm.container,
        protocol,
        ...(hostIp ? { hostIp } : {}),
      }
    })
}

export function formatPortMappingDisplay(
  pm: Pick<PortMapping, "host" | "container" | "protocol">
): string {
  const proto = pm.protocol === "udp" ? "udp" : "tcp"
  if (pm.host && pm.host > 0) {
    return proto === "udp"
      ? `${pm.host}:${pm.container}/udp`
      : `${pm.host}:${pm.container}`
  }
  return `${pm.container}/${proto}`
}

export function fromApiPortMappings(
  service: Pick<ApiService, "portMappings" | "ports" | "publishToHost">
): PortMapping[] {
  if (Array.isArray(service.portMappings) && service.portMappings.length > 0) {
    return service.portMappings.map((pm) => ({
      host: pm.hostPort,
      container: pm.containerPort,
      protocol: pm.protocol === "udp" ? "udp" : "tcp",
      ...(pm.hostIp ? { hostIp: pm.hostIp } : {}),
    }))
  }

  const ports = Array.isArray(service.ports) ? service.ports : []
  return ports.map((port) => ({
    host: service.publishToHost ? port : 0,
    container: port,
    protocol: "tcp",
  }))
}
