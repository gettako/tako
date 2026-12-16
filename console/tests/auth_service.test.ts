import { afterEach, beforeEach, describe, expect, it, mock } from "bun:test"

import { getCurrentUser, mapCurrentUser } from "../services/auth.service"
import type { ApiCurrentUser } from "../lib/api"

const BASE_USER: ApiCurrentUser = {
  id: "u1",
  name: "Supian M",
  email: "operator@gettako.dev",
  role: "owner",
  twoFactorEnabled: true,
  createdAt: "2026-01-01T00:00:00Z",
}

describe("mapCurrentUser", () => {
  it("maps an API user onto the current user profile shape", () => {
    const result = mapCurrentUser(BASE_USER)
    expect(result.id).toBe("u1")
    expect(result.name).toBe("Supian M")
    expect(result.email).toBe("operator@gettako.dev")
    expect(result.twoFactorEnabled).toBe(true)
    expect(result.createdAt).toBe("2026-01-01T00:00:00Z")
  })

  it("derives a handle from the email local-part when none is provided", () => {
    const result = mapCurrentUser(BASE_USER)
    expect(result.handle).toBe("operator")
  })

  it("prefers an explicit handle override over the email-derived one", () => {
    const result = mapCurrentUser(BASE_USER, { handle: "custom-handle" })
    expect(result.handle).toBe("custom-handle")
  })

  it("falls back to 'member' for an unrecognized role", () => {
    const result = mapCurrentUser({ ...BASE_USER, role: "superadmin" })
    expect(result.role).toBe("member")
  })

  it("keeps a recognized role (admin)", () => {
    const result = mapCurrentUser({ ...BASE_USER, role: "admin" })
    expect(result.role).toBe("admin")
  })

  it("ignores extra overrides that are undefined or empty strings", () => {
    const result = mapCurrentUser(BASE_USER, { title: "", bio: undefined })
    expect(result.title).toBe("")
    expect(result.bio).toBe("")
  })
})

describe("getCurrentUser", () => {
  const originalFetch = global.fetch

  beforeEach(() => {
    // lib/api's getAuthToken/setAuthToken guard on typeof window, which is
    // undefined in bun:test, so apiRequest just skips auth header handling.
  })

  afterEach(() => {
    global.fetch = originalFetch
  })

  it("merges /settings.user_profile_extra into the mapped profile", async () => {
    global.fetch = mock(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes("/auth/me")) {
        return new Response(
          JSON.stringify({ authenticated: true, user: BASE_USER }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
      if (url.includes("/settings")) {
        return new Response(
          JSON.stringify({
            user_profile_extra: { title: "SRE", timezone: "Asia/Makassar" },
          }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
      throw new Error(`Unexpected fetch to ${url}`)
    }) as unknown as typeof fetch

    const profile = await getCurrentUser()
    expect(profile.title).toBe("SRE")
    expect(profile.timezone).toBe("Asia/Makassar")
    expect(profile.email).toBe(BASE_USER.email)
  })

  it("falls back to an empty extra profile when /settings fails", async () => {
    global.fetch = mock(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes("/auth/me")) {
        return new Response(
          JSON.stringify({ authenticated: true, user: BASE_USER }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
      return new Response("Internal Error", { status: 500 })
    }) as unknown as typeof fetch

    const profile = await getCurrentUser()
    expect(profile.timezone).toBe("UTC")
    expect(profile.email).toBe(BASE_USER.email)
  })
})
