import type { PortOwner } from "@/services/nodes.service"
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

export const ENABLE_TRAEFIK_COMMAND =
  "curl -fsSL https://gettako.dev/install.sh | sudo bash -s -- --enable-traefik"

/** What has to happen before Traefik can run. Without an answer from the node, only the condition. */
export function describePortOwners(owners?: PortOwner[]): string {
  if (!owners) {
    return "When ports 80 and 443 are free, run this on the node to add Traefik:"
  }
  if (owners.length === 0) {
    return "Ports 80 and 443 are free. Run this on the node to add Traefik:"
  }
  const holders = new Map<string, number[]>()
  for (const { port, name, container } of owners) {
    const holder = container ? `the ${name} container` : name
    holders.set(holder, [...(holders.get(holder) ?? []), port])
  }
  const held = [...holders].map(
    ([holder, ports]) =>
      `${ports.length > 1 ? `Ports ${ports.join(" and ")} are` : `Port ${ports[0]} is`} held by ${holder}.`
  )
  return `${held.join(" ")} Free ${owners.some((o) => o.port !== owners[0].port) ? "both ports" : "it"}, then run this on the node to add Traefik:`
}
