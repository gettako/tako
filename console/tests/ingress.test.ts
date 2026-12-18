import { describe, expect, it } from "bun:test"

import { blocksNewDomains, domainsNotRouted, nodeRouting } from "../lib/ingress"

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
