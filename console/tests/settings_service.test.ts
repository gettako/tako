import { afterEach, describe, expect, it, mock } from "bun:test"

import {
  disconnectGitProvider,
  getRegistries,
  getSnapshots,
  getUsers,
  persistSetting,
} from "../services/settings.service"

describe("settings.service graceful fallbacks", () => {
  const originalFetch = global.fetch

  afterEach(() => {
    global.fetch = originalFetch
  })

  it("getSnapshots returns an empty array when the backend call fails", async () => {
    global.fetch = mock(
      async () => new Response("down", { status: 500 })
    ) as unknown as typeof fetch
    expect(await getSnapshots()).toEqual([])
  })

  it("getRegistries returns an empty array when the backend call fails", async () => {
    global.fetch = mock(
      async () => new Response("down", { status: 500 })
    ) as unknown as typeof fetch
    expect(await getRegistries()).toEqual([])
  })

  it("getUsers returns an empty array when the backend call fails", async () => {
    global.fetch = mock(
      async () => new Response("down", { status: 500 })
    ) as unknown as typeof fetch
    expect(await getUsers()).toEqual([])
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
