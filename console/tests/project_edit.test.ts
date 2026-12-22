import { afterEach, describe, expect, it } from "bun:test"
import { projectFieldsSchema } from "@/components/projects/create-project-dialog"
import { updateProject } from "@/services/projects.service"

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

describe("project edit", () => {
  it("validates edits like the create form", () => {
    const ok = projectFieldsSchema.safeParse({
      name: "Identity",
      slug: "identity",
      description: "",
      environment: "production",
    })
    expect(ok.success).toBe(true)
    expect(
      projectFieldsSchema.safeParse({
        name: "Identity",
        slug: "Bad Slug",
        description: "",
        environment: "production",
      }).success
    ).toBe(false)
  })

  it("sends a PATCH with only the given fields and keeps an empty description", async () => {
    let seen: { url: string; method?: string; body?: string } | null = null
    globalThis.fetch = (async (url: string, init?: RequestInit) => {
      seen = {
        url: String(url),
        method: init?.method,
        body: String(init?.body),
      }
      return new Response(
        JSON.stringify({
          id: "p1",
          name: "Renamed",
          slug: "renamed",
          description: "",
          environment: "staging",
        }),
        { status: 200, headers: { "content-type": "application/json" } }
      )
    }) as typeof fetch

    const project = await updateProject("p1", {
      name: "Renamed",
      description: "",
    })
    expect(seen!.method).toBe("PATCH")
    expect(seen!.url).toContain("/projects/p1")
    expect(JSON.parse(seen!.body!)).toEqual({
      name: "Renamed",
      description: "",
    })
    expect(project.name).toBe("Renamed")
  })
})
