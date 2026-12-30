import { describe, expect, test } from "bun:test"

import {
  hasDifferentIngressAddress,
  observedIngressAddress,
} from "@/lib/proxy-address"

const domain = "app.example.com"
const node = "203.0.113.7"
const edge = "198.51.100.10"
const visitor = "192.0.2.12"
const now = Date.parse("2026-01-02T12:00:00Z")
const recent = "2026-01-02T11:50:00Z"

describe("proxy address warning", () => {
  test("does not warn when DNS includes the node address", () => {
    expect(
      hasDifferentIngressAddress({
        status: "resolves_here",
        resolvedIps: [node, edge],
        record: `A ${domain} ${node}`,
      })
    ).toBe(false)
  })

  test("requires both an address to compare and a DNS answer", () => {
    expect(
      hasDifferentIngressAddress({
        status: "resolves_elsewhere",
        resolvedIps: [edge],
      })
    ).toBe(false)
    expect(
      hasDifferentIngressAddress({
        status: "unresolved",
        resolvedIps: [],
        record: `A ${domain} ${node}`,
      })
    ).toBe(false)
  })

  test("a NAT mismatch can show advice without reporting an observed proxy address", () => {
    expect(
      hasDifferentIngressAddress({
        status: "resolves_elsewhere",
        resolvedIps: [edge],
        record: `A ${domain} ${node}`,
      })
    ).toBe(true)
    expect(
      observedIngressAddress(
        domain,
        [edge],
        [{ host: domain, clientIp: visitor, at: recent }],
        now
      )
    ).toBeUndefined()
  })

  test("reports a recent visitor address only for the matching domain", () => {
    expect(
      observedIngressAddress(
        domain,
        [edge],
        [
          { host: "other.example.com", clientIp: edge, at: recent },
          { host: domain, clientIp: edge, at: "2025-12-31T12:00:00Z" },
        ],
        now
      )
    ).toBeUndefined()
    expect(
      observedIngressAddress(
        domain,
        [edge],
        [{ host: "APP.EXAMPLE.COM:443", clientIp: edge, at: recent }],
        now
      )
    ).toBe(edge)
  })
})
