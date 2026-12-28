import {
  ShieldCheckIcon,
  ShieldIcon,
  ShieldWarningIcon,
} from "@phosphor-icons/react"

import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

const STATES = {
  running: {
    Icon: ShieldCheckIcon,
    text: "Fugu WAF is running",
    className: "text-emerald-600",
  },
  degraded: {
    Icon: ShieldWarningIcon,
    text: "Fugu WAF is degraded",
    className: "text-amber-600 dark:text-amber-400",
  },
  engine_down: {
    Icon: ShieldWarningIcon,
    text: "Fugu WAF cannot reach CrowdSec",
    className: "text-destructive",
  },
  down: {
    Icon: ShieldWarningIcon,
    text: "Fugu WAF is down",
    className: "text-destructive",
  },
  applying: {
    Icon: ShieldIcon,
    text: "Fugu WAF is being set up",
    className: "text-muted-foreground",
  },
  unknown: {
    Icon: ShieldIcon,
    text: "Fugu WAF state unknown",
    className: "text-muted-foreground",
  },
} as const

/** Nodes without Fugu stay unmarked, as it is optional. */
export function NodeFuguShield({ state }: { state: ClusterNode["fugu"] }) {
  if (!state) return null
  const { Icon, text, className } = STATES[state]
  return (
    // Above the link that covers a node card, so that the tooltip opens.
    <span
      title={text}
      className={cn("relative z-10 inline-flex shrink-0", className)}
    >
      <Icon aria-hidden="true" className="size-4" />
      <span className="sr-only">{text}</span>
    </span>
  )
}
