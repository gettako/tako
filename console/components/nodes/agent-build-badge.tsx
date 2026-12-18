import type { ClusterNode } from "@/types/platform"
import { cn } from "@/lib/utils"

const LABELS = {
  behind: {
    text: "behind master",
    title: "This agent was built earlier than the master. Update it.",
    className: "border-amber-500/30 bg-amber-500/10 text-amber-600",
  },
  ahead: {
    text: "ahead of master",
    title: "This agent was built later than the master.",
    className: "border-sky-500/30 bg-sky-500/10 text-sky-600",
  },
  differs: {
    text: "differs from master",
    title: "This agent runs a different commit than the master.",
    className: "border-border bg-muted text-muted-foreground",
  },
} as const

/** Marks an agent whose build is not the master's. Nothing is shown when it matches or is unknown. */
export function AgentBuildBadge({
  build,
  onUpdate,
}: {
  build: ClusterNode["agentBuild"]
  /** When set, a node that is behind the master gets an update button in place of the label. */
  onUpdate?: () => void
}) {
  if (build !== "behind" && build !== "ahead" && build !== "differs") {
    return null
  }
  const { text, title, className } = LABELS[build]
  if (build === "behind" && onUpdate) {
    return (
      <button
        type="button"
        title="Update this node to the latest version"
        onClick={(e) => {
          e.stopPropagation()
          e.preventDefault()
          onUpdate()
        }}
        className={cn(
          "relative z-10 shrink-0 rounded-sm border px-1.5 py-0.5 text-[10px] font-medium transition-colors hover:bg-amber-500/20",
          className
        )}
      >
        {text}, update
      </button>
    )
  }
  return (
    <span
      title={title}
      className={cn(
        "shrink-0 rounded-sm border px-1.5 py-0.5 text-[10px] font-medium",
        className
      )}
    >
      {text}
    </span>
  )
}
