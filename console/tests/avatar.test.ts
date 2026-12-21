import { describe, expect, it } from "bun:test"
import { avatarHue, squareCrop } from "@/lib/avatar"

describe("squareCrop", () => {
  it("takes the centre square of a landscape image", () => {
    expect(squareCrop(1600, 900)).toEqual({ sx: 350, sy: 0, size: 900 })
  })

  it("takes the centre square of a portrait image", () => {
    expect(squareCrop(600, 1000)).toEqual({ sx: 0, sy: 200, size: 600 })
  })

  it("keeps a square image whole", () => {
    expect(squareCrop(400, 400)).toEqual({ sx: 0, sy: 0, size: 400 })
  })
})

describe("avatarHue", () => {
  it("is stable for the same id and within the colour wheel", () => {
    const a = avatarHue("usr_admin")
    expect(avatarHue("usr_admin")).toBe(a)
    expect(a).toBeGreaterThanOrEqual(0)
    expect(a).toBeLessThan(360)
  })

  it("differs between users", () => {
    expect(avatarHue("member-1")).not.toBe(avatarHue("member-2"))
  })
})
