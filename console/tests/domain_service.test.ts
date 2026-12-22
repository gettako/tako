import { afterEach, describe, expect, it, mock } from "bun:test"

import {
  getDomainConfig,
  getNodeTraefikFiles,
  verifyDomain,
} from "../services/domain.service"
import { describeDomainDns } from "../lib/domain"

describe("getDomainConfig", () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  function mockSettings(settings: Record<string, unknown>) {
    global.fetch = mock(async () => {
      return new Response(JSON.stringify(settings), {
        status: 200,
        headers: { "content-type": "application/json" },
      })
    }) as unknown as typeof fetch
  }

  it("reads domain_settings when present", async () => {
    mockSettings({
      domain_settings: {
        domain: "console.gettako.dev",
        sslActive: true,
        sslAutoRenew: false,
        dnsProvider: "cloudflare",
        sslStatus: "active",
        dnsVerified: true,
      },
    })

    const config = await getDomainConfig()
    expect(config.domain).toBe("console.gettako.dev")
    expect(config.sslActive).toBe(true)
    expect(config.sslAutoRenew).toBe(false)
    expect(config.dnsProvider).toBe("cloudflare")
    expect(config.sslStatus).toBe("active")
    expect(config.dnsVerified).toBe(true)
  })

  it("falls back to platform_settings.clusterDomain when domain_settings is empty", async () => {
    mockSettings({
      platform_settings: {
        clusterDomain: "legacy.gettako.dev",
        dnsProvider: "http01",
      },
    })

    const config = await getDomainConfig()
    expect(config.domain).toBe("legacy.gettako.dev")
    expect(config.dnsProvider).toBe("http01")
  })

  it("defaults sslAutoRenew to true and dnsProvider to http01 when unset", async () => {
    mockSettings({})

    const config = await getDomainConfig()
    expect(config.domain).toBe("")
    expect(config.sslActive).toBe(false)
    expect(config.sslAutoRenew).toBe(true)
    expect(config.dnsProvider).toBe("http01")
    expect(config.sslStatus).toBe("pending_dns")
    expect(config.dnsVerified).toBe(false)
  })

  it("respects an explicit sslAutoRenew: false over the default", async () => {
    mockSettings({ domain_settings: { sslAutoRenew: false } })

    const config = await getDomainConfig()
    expect(config.sslAutoRenew).toBe(false)
  })
})

describe("domain checks and traefik files", () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  function mockRoute(call: string, reply: unknown) {
    const bodies: unknown[] = []
    global.fetch = mock(async (url: RequestInfo | URL, init?: RequestInit) => {
      const known = `${init?.method} ${String(url)}` === call
      if (init?.body) bodies.push(JSON.parse(String(init.body)))
      return Response.json(known ? reply : { error: "not found" }, {
        status: known ? 200 : 404,
      })
    }) as unknown as typeof fetch
    return bodies
  }

  // #309: the server always answers valid: true; dnsVerified holds the result.
  it("reports a domain as verified only when the server says so", async () => {
    const call = "POST /api/v1/settings/domain/verify"
    const answers = [
      { valid: true, dnsVerified: false, message: "No DNS A record found." },
      { valid: true, dnsVerified: true, message: "DNS points here." },
      { ok: false, dnsVerified: true, message: "Certificate is missing." },
      { valid: true },
    ]
    const seen = []
    for (const answer of answers) {
      mockRoute(call, answer)
      seen.push((await verifyDomain("a.example.com")).ok)
    }
    expect(seen).toEqual([false, true, false, false])
  })

  it("asks the server to check the custom address", async () => {
    const bodies = mockRoute("POST /api/v1/settings/domain/verify", {})
    await verifyDomain("a.example.com", "198.51.100.42")
    expect(bodies).toEqual([
      { domain: "a.example.com", expectedIp: "198.51.100.42" },
    ])
  })

  // #255
  it("keeps tako.yml in the file list the server sends", async () => {
    mockRoute("GET /api/v1/nodes/n1/traefik/files", [{ name: "tako.yml" }])
    expect((await getNodeTraefikFiles("n1")).map((f) => f.name)).toEqual([
      "tako.yml",
    ])
  })
})

describe("describeDomainDns", () => {
  it("says where a domain points and which record to create", () => {
    expect(
      describeDomainDns("a.example.com", {
        status: "resolves_here",
        resolvedIps: ["203.0.113.5"],
      })
    ).toBe("a.example.com resolves to this node.")
    expect(
      describeDomainDns("a.example.com", {
        status: "resolves_elsewhere",
        resolvedIps: ["198.51.100.1"],
        record: "A a.example.com 203.0.113.5",
      })
    ).toBe(
      "a.example.com resolves to 198.51.100.1, not this node. Create A a.example.com 203.0.113.5."
    )
    expect(
      describeDomainDns("a.example.com", {
        status: "unresolved",
        resolvedIps: [],
        record: "A a.example.com 203.0.113.5",
      })
    ).toBe(
      "a.example.com does not resolve yet. Create A a.example.com 203.0.113.5."
    )
  })
})
