import type { ClusterNode } from "@/types/platform"

const LABELS = {
  disabled: {
    text: "No ingress",
    hint: "Installed with --no-traefik. Domains and HTTPS are not routed on this node until Traefik is enabled.",
  },
  degraded: {
    text: "Ingress down",
    hint: "Traefik is not running on this node (ports 80/443 may be taken). Domains are not routed.",
  },
} as const

/** Shown only when the node cannot route traffic; healthy nodes stay unmarked. */
export function NodeIngressBadge({
  status,
}: {
  status: ClusterNode["ingressStatus"]
}) {
  if (status !== "disabled" && status !== "degraded") return null
  const label = LABELS[status]
  return (
    <span
      title={label.hint}
      className="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 font-mono text-[10px] tracking-wider text-amber-600 uppercase dark:text-amber-400"
    >
      {label.text}
    </span>
  )
}
