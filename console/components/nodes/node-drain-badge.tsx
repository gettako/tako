import type { ClusterNode } from "@/types/platform"

/** Shown only while a node is being emptied, and once it is empty. */
export function NodeDrainBadge({
  node,
}: {
  node: Pick<ClusterNode, "draining" | "drained">
}) {
  if (!node.draining) return null
  return (
    <span
      title={
        node.drained
          ? "Nothing runs here any more. The node can be switched off or removed."
          : "Nothing new is deployed to this node."
      }
      className="tk-label border border-border bg-muted px-1.5 py-0.5 text-foreground"
    >
      {node.drained ? "Drained" : "Draining"}
    </span>
  )
}
