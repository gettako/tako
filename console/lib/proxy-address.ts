import type { DomainDnsResult } from "@/services/services.service"

export function hasDifferentIngressAddress(dns: DomainDnsResult | undefined) {
  return (
    dns?.status === "resolves_elsewhere" &&
    !!dns.record &&
    dns.resolvedIps.length > 0
  )
}

export function observedIngressAddress(
  domain: string,
  addresses: string[],
  samples: { host?: string; clientIp: string; at: string }[],
  now = Date.now()
) {
  const recent = now - 24 * 60 * 60 * 1000
  return samples.find(({ host, clientIp, at }) => {
    const time = Date.parse(at)
    return (
      host?.toLowerCase().split(":")[0].replace(/\.$/, "") === domain &&
      time >= recent &&
      time <= now &&
      addresses.includes(clientIp)
    )
  })?.clientIp
}
