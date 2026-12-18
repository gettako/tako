import { afterEach, describe, expect, it, mock } from "bun:test"

import {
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
