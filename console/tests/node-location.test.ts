import { describe, expect, it } from "bun:test"

import { parseNodeLocation, roundCoordinate } from "@/lib/node-location"
import {
  getNodeGeo,
  percentToLatLng,
  projectCoordinatesToPercent,
} from "@/lib/node-geo"
import type { ClusterNode } from "@/types/platform"

describe("node location form", () => {
  it("accepts a place in Kalimantan and trims the city", () => {
    const r = parseNodeLocation({
      latitude: "-2.2136",
      longitude: "113.9213",
      city: "  Palangka Raya ",
    })
    expect(r).toEqual({
      ok: true,
      latitude: -2.2136,
      longitude: 113.9213,
      city: "Palangka Raya",
    })
  })

  it("treats 0,0 as a place and a decimal comma as a point", () => {
    expect(
      parseNodeLocation({ latitude: "0", longitude: "0", city: "" }).ok
    ).toBe(true)
    const r = parseNodeLocation({ latitude: "-2,5", longitude: "10", city: "" })
    expect(r.ok && r.latitude).toBe(-2.5)
  })

  it("allows a label with no position, but not half a position", () => {
    expect(
      parseNodeLocation({ latitude: "", longitude: " ", city: " Rack 3 " })
    ).toEqual({ ok: true, latitude: null, longitude: null, city: "Rack 3" })
    const half = parseNodeLocation({ latitude: "1", longitude: "", city: "" })
    expect(half.ok).toBe(false)
    if (!half.ok) expect(half.errors.longitude).toBe("Required with latitude")
  })

  it("rejects non numeric and out of range values", () => {
    const r = parseNodeLocation({ latitude: "x", longitude: "abc", city: "" })
    expect(r.ok).toBe(false)
    if (!r.ok) {
      expect(r.errors.latitude).toBe("Enter a number")
      expect(r.errors.longitude).toBe("Enter a number")
    }
    const range = parseNodeLocation({
      latitude: "91",
      longitude: "-181",
      city: "",
    })
    expect(range.ok).toBe(false)
    if (!range.ok) {
      expect(range.errors.latitude).toContain("90")
      expect(range.errors.longitude).toContain("180")
    }
    const city = parseNodeLocation({
      latitude: "1",
      longitude: "1",
      city: "a".repeat(81),
    })
    expect(city.ok).toBe(false)
  })

  it("rounds a dragged coordinate to four decimals", () => {
    expect(roundCoordinate(-2.213649)).toBe(-2.2136)
  })
})

describe("map position of a node", () => {
  it("round-trips a point through the map projection", () => {
    // Palangka Raya, Kalimantan. A pin snaps to the dot grid, so the way back
    // lands within a degree, not exactly on the input.
    const { pinX, pinY } = projectCoordinatesToPercent(-2.2136, 113.9213)
    const back = percentToLatLng((pinX / 198) * 100, (pinY / 100) * 100)
    expect(Math.abs(back.lat - -2.2136)).toBeLessThan(1.2)
    expect(Math.abs(back.lng - 113.9213)).toBeLessThan(1.2)
  })

  it("keeps east, west, north and south in the right directions", () => {
    const a = percentToLatLng(40, 40)
    const east = percentToLatLng(60, 40)
    const south = percentToLatLng(40, 60)
    expect(east.lng).toBeGreaterThan(a.lng)
    expect(south.lat).toBeLessThan(a.lat)
  })

  it("has no position until coordinates exist", () => {
    const base = {
      location: { code: "UNKNOWN", name: "Location not set", flag: "" },
    } as ClusterNode
    expect(getNodeGeo(base)).toBeNull()
    const placed = {
      location: {
        code: "CUSTOM",
        name: "Custom",
        flag: "",
        lat: -2.2,
        lng: 113.9,
      },
    } as ClusterNode
    expect(getNodeGeo(placed)?.lat).toBe(-2.2)
  })
})
