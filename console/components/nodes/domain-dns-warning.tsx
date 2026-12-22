import type { DomainDnsResult } from "@/services/services.service"

/** The domains that stop working when their service moves to targetName. */
export function DomainDnsWarning({
  domains,
  targetName,
}: {
  domains: { domain: string; dns: DomainDnsResult }[]
  targetName?: string
}) {
  const elsewhere = domains.filter((d) => d.dns.status !== "resolves_here")
  if (elsewhere.length === 0) return null
  return (
    <div className="space-y-1 border border-border p-3">
      <p className="font-semibold text-amber-700 dark:text-amber-500">
        These domains stop working after the move until their DNS points to{" "}
        {targetName}:
      </p>
      <ul className="space-y-1 text-muted-foreground">
        {elsewhere.map((d) => (
          <li key={d.domain} className="break-words">
            {d.domain}{" "}
            {d.dns.resolvedIps.length > 0
              ? `points to ${d.dns.resolvedIps.join(", ")}`
              : "does not resolve"}
            .{d.dns.record && ` Create ${d.dns.record}.`}
          </li>
        ))}
      </ul>
    </div>
  )
}
