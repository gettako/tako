"use client"

import { WarningIcon } from "@phosphor-icons/react"
import { useQueries, useQuery } from "@tanstack/react-query"

import {
  hasDifferentIngressAddress,
  observedIngressAddress,
} from "@/lib/proxy-address"
import { getFuguEvents } from "@/services/fugu.service"
import {
  checkDomainDns,
  getServiceAccessLog,
} from "@/services/services.service"
import type { ProjectService } from "@/types/platform"

const STALE_TIME = 5 * 60 * 1000

export function ProxyAddressWarning({
  service,
  kind,
}: {
  service: Pick<ProjectService, "id" | "targetNodeId" | "domains">
  kind: "fugu" | "rate-limit"
}) {
  const domains = [
    ...new Set(
      (service.domains ?? [])
        .map(({ domain }) => domain.toLowerCase().replace(/\.$/, ""))
        .filter((domain) => domain && !domain.startsWith("*."))
    ),
  ]
  const dns = useQueries({
    queries: domains.map((domain) => ({
      queryKey: ["domain-dns", service.id, service.targetNodeId, domain],
      queryFn: () => checkDomainDns(service.id, domain),
      staleTime: STALE_TIME,
      retry: false,
    })),
  })
  const candidates = domains.flatMap((domain, index) => {
    const result = dns[index]?.data
    return result && hasDifferentIngressAddress(result)
      ? [{ domain, addresses: result.resolvedIps }]
      : []
  })
  const samples = useQuery<{ host?: string; clientIp: string; at: string }[]>({
    queryKey: ["proxy-address", service.id, service.targetNodeId, kind],
    queryFn: async () =>
      kind === "fugu"
        ? getFuguEvents({ service: service.id })
        : (await getServiceAccessLog(service.id)).flatMap((entry) =>
            entry.nodeId === service.targetNodeId && entry.peerIp
              ? [
                  {
                    host: entry.host,
                    clientIp: entry.peerIp,
                    at: entry.timestamp,
                  },
                ]
              : []
          ),
    enabled: candidates.length > 0,
    staleTime: STALE_TIME,
    retry: false,
  })
  if (candidates.length === 0) return null

  const matched = candidates
    .map(({ domain, addresses }) => ({
      domain,
      ip: observedIngressAddress(domain, addresses, samples.data ?? []),
    }))
    .find(({ ip }) => ip)
  const affected = matched?.domain ?? candidates[0].domain
  const more = !matched && candidates.length > 1 ? candidates.length - 1 : 0

  return (
    <output className="flex gap-2 text-xs wrap-anywhere text-amber-700 dark:text-amber-500">
      <WarningIcon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
      <span>
        {matched ? (
          <>
            {kind === "fugu"
              ? `Fugu recorded ${matched.ip} as a visitor address for ${affected}.`
              : `Traefik received a connection from ${matched.ip} for ${affected}.`}{" "}
            DNS for this domain points to that address.
          </>
        ) : (
          <>
            DNS for {affected}
            {more > 0 ? ` and ${more} more` : ""} does not match the node
            address Tako knows.
          </>
        )}{" "}
        {kind === "fugu" ? (
          <>
            If traffic goes through a CDN or reverse proxy, a ban can affect
            everyone behind it.{" "}
            <a
              href="https://docs.gettako.dev/fugu/reference#behind-a-cdn"
              className="underline underline-offset-2"
            >
              Configure trusted proxies in Traefik and Fugu.
            </a>
          </>
        ) : (
          <>
            If traffic goes through a CDN or reverse proxy, visitors behind it
            share this limit. Set the limit on that proxy instead.
          </>
        )}
      </span>
    </output>
  )
}
