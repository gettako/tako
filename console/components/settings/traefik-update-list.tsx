import {
  CheckCircleIcon,
  CircleNotchIcon,
  XCircleIcon,
} from "@phosphor-icons/react"

import type { TraefikRow } from "@/hooks/use-traefik-update"

const LABEL: Partial<Record<TraefikRow["state"], string>> = {
  loading: "Checking...",
  offline: "Not connected",
  disabled: "No Traefik",
  unknown: "Version unknown",
}

function Version({ row }: { row: TraefikRow }) {
  if (LABEL[row.state]) return LABEL[row.state]
  if (!row.current) return null
  if (row.current === row.pinned) return row.current
  return (
    <span className="text-foreground">
      {row.current}
      <span aria-hidden="true" className="text-muted-foreground">
        {" → "}
      </span>
      <span className="sr-only"> to </span>
      {row.pinned}
    </span>
  )
}

export function TraefikUpdateList({ rows }: { rows: TraefikRow[] }) {
  return (
    <ul
      aria-label="Traefik on each node"
      className="max-h-72 divide-y divide-border overflow-y-auto border-y border-border"
    >
      {rows.map((row) => (
        <li key={row.node.id} className="py-2.5 text-sm">
          <div className="flex items-center gap-3">
            <span className="min-w-0 flex-1 truncate" title={row.node.name}>
              {row.node.name}
            </span>
            <span className="shrink-0 font-mono text-xs text-muted-foreground">
              <Version row={row} />
            </span>
            {row.state === "updating" && (
              <CircleNotchIcon
                aria-label="Updating"
                className="size-4 shrink-0 animate-spin text-primary"
              />
            )}
            {row.state === "updated" && (
              <CheckCircleIcon
                aria-label="Updated"
                className="size-4 shrink-0 text-emerald-500"
              />
            )}
            {row.state === "failed" && (
              <XCircleIcon
                aria-label="Failed"
                className="size-4 shrink-0 text-destructive"
              />
            )}
          </div>
          {row.error && (
            <p role="alert" className="mt-1 text-xs text-destructive">
              {row.error}
            </p>
          )}
        </li>
      ))}
    </ul>
  )
}
