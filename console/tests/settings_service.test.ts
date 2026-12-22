import { afterEach, beforeEach, describe, expect, it, mock } from "bun:test"

import {
  addUserInvite,
  disconnectGitProvider,
  getRegistries,
  getSnapshots,
  getUserInvites,
  getUsers,
  persistSetting,
  revokeUserInvite,
} from "../services/settings.service"

describe("settings.service failed reads", () => {
  const originalFetch = global.fetch
  const requests: string[] = []

  beforeEach(() => {
    requests.length = 0
    global.fetch = mock(async (url: string, init?: RequestInit) => {
      requests.push(`${init?.method ?? "GET"} ${url}`)
      return Response.json({ error: "database is locked" }, { status: 500 })
    }) as unknown as typeof fetch
  })

  afterEach(() => {
    global.fetch = originalFetch
  })

  // #324: these answered [], so an outage looked like an empty cluster.
  for (const read of [getSnapshots, getRegistries, getUsers, getUserInvites]) {
    it(`${read.name} passes the error on`, async () => {
      await expect(read()).rejects.toThrow("database is locked")
    })
  }

  // #352: the failed read counted as "no invites" and was written back.
  it("does not write the invites when they could not be read", async () => {
    await expect(addUserInvite("sam@example.com", "member")).rejects.toThrow(
      "database is locked"
    )
    await expect(revokeUserInvite("inv-1")).rejects.toThrow(
      "database is locked"
    )
    expect(requests.filter((r) => !r.startsWith("GET"))).toEqual([])
  })
})

describe("persistSetting", () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it("PUTs to /settings/<url-encoded key> with { value } as the body", async () => {
    let capturedUrl = ""
    let capturedInit: RequestInit | undefined

    global.fetch = mock(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        capturedUrl = String(input)
        capturedInit = init
        return new Response("{}", {
          status: 200,
          headers: { "content-type": "application/json" },
        })
      }
    ) as unknown as typeof fetch

    await persistSetting("user profile/extra", { title: "SRE" })

    expect(capturedUrl).toContain("/settings/user%20profile%2Fextra")
    expect(capturedInit?.method).toBe("PUT")
    expect(JSON.parse(String(capturedInit?.body))).toEqual({
      value: { title: "SRE" },
    })
  })
})

// #305, #306
describe("disconnectGitProvider", () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  function mockServer(settings: Response) {
    const calls: string[] = []
    global.fetch = mock(async (url: RequestInfo | URL, init?: RequestInit) => {
      const call = `${init?.method} ${String(url)}`
      calls.push(call)
      if (call === "DELETE /api/v1/github/app")
        return Response.json({ ok: true })
      if (call === "GET /api/v1/settings") return settings
      return Response.json({ error: "not found" }, { status: 404 })
    }) as unknown as typeof fetch
    return calls
  }

  it("deletes the app for the id the server gives an account", async () => {
    const calls = mockServer(Response.json({ git_providers: null }))
    await disconnectGitProvider("git-gh-acme")
    expect(calls).toEqual(["DELETE /api/v1/github/app", "GET /api/v1/settings"])
  })

  it("fails while the server still lists the provider", async () => {
    mockServer(Response.json({ git_providers: [{ id: "git-gh-acme" }] }))
    await expect(disconnectGitProvider("git-gh-acme")).rejects.toThrow(
      "still connected"
    )
  })

  it("fails and writes nothing when settings cannot be read", async () => {
    const calls = mockServer(
      Response.json({ error: "database is locked" }, { status: 500 })
    )
    await expect(disconnectGitProvider("git-gh-acme")).rejects.toThrow(
      "database is locked"
    )
    expect(calls.some((call) => call.startsWith("PUT"))).toBe(false)
  })
})
