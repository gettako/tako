import { describe, expect, it, test } from "bun:test"

import {
  blocksNewDomains,
  describePortOwners,
  domainsNotRouted,
  nodeRouting,
} from "../lib/ingress"

describe("node routing", () => {
  it("only a node that says it has no ingress blocks new domains", () => {
    expect(blocksNewDomains({ ingressStatus: "disabled" })).toBe(true)
    expect(blocksNewDomains({ ingressStatus: "active" })).toBe(false)
    expect(blocksNewDomains({ ingressStatus: "degraded" })).toBe(false)
    expect(blocksNewDomains({ ingressStatus: undefined })).toBe(false)
    expect(blocksNewDomains(undefined)).toBe(false)
  })

  it("a node that has not reported is unknown, not unrouted", () => {
    expect(nodeRouting({ ingressStatus: undefined })).toBe("unknown")
    expect(domainsNotRouted({ ingressStatus: undefined })).toBe(false)
  })

  it("existing domains are not routed without Traefik or while it is down", () => {
    expect(domainsNotRouted({ ingressStatus: "disabled" })).toBe(true)
    expect(domainsNotRouted({ ingressStatus: "degraded" })).toBe(true)
    expect(domainsNotRouted({ ingressStatus: "active" })).toBe(false)
  })
})

describe("describePortOwners", () => {
  const dokploy = { name: "dokploy-traefik", container: true }
  test.each([
    [undefined, "When ports 80 and 443 are free, run this"],
    [[], "Ports 80 and 443 are free. Run this"],
    [
      [
        { port: 80, ...dokploy },
        { port: 443, ...dokploy },
      ],
      "Ports 80 and 443 are held by the dokploy-traefik container. Free both ports, then",
    ],
    [
      [
        { port: 80, name: "nginx", container: false },
        { port: 443, ...dokploy },
      ],
      "Port 80 is held by nginx. Port 443 is held by the dokploy-traefik container. Free both ports, then",
    ],
    [
      [{ port: 443, ...dokploy }],
      "Port 443 is held by the dokploy-traefik container. Free it, then",
    ],
  ])("%j", (owners, start) => {
    expect(describePortOwners(owners)).toStartWith(start)
  })
})
