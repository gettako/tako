import { describe, expect, it } from "bun:test"

import { COUNTRY_CENTROIDS, countryCentroid } from "@/lib/country-centroids"
import { takeNewEvents } from "@/lib/access-log-stream"

describe("country centroids", () => {
  it("keeps every entry on Earth and uses two letter codes", () => {
    for (const [code, [lat, lng]] of Object.entries(COUNTRY_CENTROIDS)) {
      expect(code).toMatch(/^[A-Z]{2}$/)
      expect(Math.abs(lat)).toBeLessThanOrEqual(90)
      expect(Math.abs(lng)).toBeLessThanOrEqual(180)
    }
  })

  it("puts well known countries in the right hemisphere", () => {
    expect(countryCentroid("id")?.lat).toBeLessThan(5)
    expect(countryCentroid("ID")?.lng).toBeGreaterThan(95)
    expect(countryCentroid("US")?.lng).toBeLessThan(-60)
    expect(countryCentroid("AU")?.lat).toBeLessThan(0)
    expect(countryCentroid("DE")?.lat).toBeGreaterThan(45)
  })

  it("has nothing for an unknown or missing code", () => {
    expect(countryCentroid("ZZ")).toBeNull()
    expect(countryCentroid("")).toBeNull()
    expect(countryCentroid(undefined)).toBeNull()
  })
})

describe("access log events", () => {
  it("carry the country the server resolved, and nothing when it did not", () => {
    const row = {
      timestamp: "2026-06-07T10:00:01Z",
      clientIp: "203.0.113.5",
      method: "GET",
      path: "/",
      protocol: "HTTP/1.1",
      statusCode: 200,
      durationMs: 3,
      routerName: "r",
      serviceName: "s",
      userAgent: "test",
      nodeId: "n1",
    }
    const [withCountry, without] = takeNewEvents(new Set(), [
      { ...row, country: "ID" },
      { ...row, path: "/b" },
    ])
    expect(withCountry.country).toBe("ID")
    expect(without.country).toBeUndefined()
  })
})
