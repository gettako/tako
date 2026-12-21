import { NODE_ROLE, type ClusterNode } from "@/types/platform"
import { cn } from "@/lib/utils"

export function NodeRoleBadge({ role }: { role: ClusterNode["role"] }) {
  return (
    <span
      className={cn(
        "tk-label px-1.5 py-0.5",
        role === NODE_ROLE.MASTER
          ? "border border-border bg-muted text-primary"
          : "bg-muted text-muted-foreground"
      )}
    >
      {role}
    </span>
  )
}
