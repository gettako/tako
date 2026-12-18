import { afterEach, describe, expect, it, mock } from "bun:test"

import { ApiError, apiDelete, apiGet, apiPost, apiPut } from "../lib/api"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("lib/api client", () => {
  it("parses JSON responses and handles 204 No Content", async () => {
    globalThis.fetch = mock(async () => {
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { "content-type": "application/json" },
      })
    }) as unknown as typeof fetch
    expect(await apiGet<{ ok: boolean }>("/ping")).toEqual({ ok: true })

    globalThis.fetch = mock(async () => {
      return new Response(null, { status: 204 })
    }) as unknown as typeof fetch
    expect(await apiDelete("/items/1")).toBeUndefined()
  })

  it("returns plain text responses for non-JSON content types", async () => {
    globalThis.fetch = mock(async () => {
      return new Response("pong", {
        status: 200,
        headers: { "content-type": "text/plain" },
      })
    }) as unknown as typeof fetch
    expect(await apiGet<string>("/ping")).toBe("pong")
  })

  it("maps 401, 403, 404, and 500 responses to ApiError with message extraction", async () => {
    const cases = [
      {
        status: 401,
        body: { error: "Unauthorized" },
        expected: "Unauthorized",
      },
      {
        status: 403,
        body: { message: "Admin required" },
        expected: "Admin required",
      },
      { status: 404, body: { error: "Not found" }, expected: "Not found" },
      {
        status: 500,
        body: "Internal error",
        expected: "Request failed with status 500",
      },
    ]

    for (const c of cases) {
      globalThis.fetch = mock(async () => {
        const bodyText =
          typeof c.body === "string" ? c.body : JSON.stringify(c.body)
        return new Response(bodyText, {
          status: c.status,
          headers: {
            "content-type":
              typeof c.body === "string" ? "text/plain" : "application/json",
          },
        })
      }) as unknown as typeof fetch

      try {
        await apiPost("/test", { a: 1 })
        throw new Error("Expected apiPost to reject")
      } catch (err) {
        expect(err).toBeInstanceOf(ApiError)
        expect((err as ApiError).status).toBe(c.status)
        expect((err as ApiError).message).toBe(c.expected)
      }
    }
  })

  it("maps network fetch rejections to ApiError status 0", async () => {
    globalThis.fetch = mock(async () => {
      throw new TypeError("Failed to fetch")
    }) as unknown as typeof fetch

    await expect(apiPut("/services/1/env", [])).rejects.toMatchObject({
      name: "ApiError",
      status: 0,
      message: "Tako server is unreachable",
    })
  })
})
