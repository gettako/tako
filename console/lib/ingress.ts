import type { ClusterNode } from "@/types/platform"

/** What Tako can say about routing on a node. A node that has not reported yet is "unknown", never "none". */
export type NodeRouting = "routed" | "none" | "down" | "unknown"

export function nodeRouting(
  node?: Pick<ClusterNode, "ingressStatus">
): NodeRouting {
  switch (node?.ingressStatus) {
    case "active":
      return "routed"
    case "disabled":
      return "none"
    case "degraded":
      return "down"
    default:
      return "unknown"
  }
}

/** True when domains on this node can never be served, so adding one is refused. */
export function blocksNewDomains(
  node?: Pick<ClusterNode, "ingressStatus">
): boolean {
  return nodeRouting(node) === "none"
}

/** True when existing domains on this node are not being served right now. */
export function domainsNotRouted(
  node?: Pick<ClusterNode, "ingressStatus">
): boolean {
  const r = nodeRouting(node)
  return r === "none" || r === "down"
}

export const NO_INGRESS_REASON =
  "This node has no ingress, so Tako cannot route domains on it. Enable Traefik with install.sh --enable-traefik, or route the hostname in the ingress that owns ports 80 and 443."
