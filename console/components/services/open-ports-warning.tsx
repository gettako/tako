import { WarningIcon } from "@phosphor-icons/react"

/** Names the ports that reach a service without Traefik, and so without what protects it. */
export function OpenPortsWarning({
  ports,
  without,
}: {
  ports: string[]
  without: string
}) {
  if (ports.length === 0) return null
  return (
    <p className="flex gap-2 text-xs wrap-anywhere text-amber-700 dark:text-amber-500">
      <WarningIcon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
      <span>
        Anyone can reach this service without {without} on published{" "}
        {ports.length === 1 ? "port" : "ports"} {ports.join(", ")}. Remove{" "}
        {ports.length === 1 ? "it" : "them"} or publish on 127.0.0.1 only.
      </span>
    </p>
  )
}
