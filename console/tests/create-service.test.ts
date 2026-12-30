import { describe, expect, it } from "bun:test"

import { defaultTargetNode, slugify } from "../lib/create-service"
import { serviceSchema } from "../lib/create-service-schema"
import { adaptService } from "../lib/adapters"
import type { ApiService } from "../lib/api"
import { SERVICE_STATUS, SERVICE_TYPE } from "../types/platform"

const valid = {
  type: SERVICE_TYPE.DOCKERFILE,
  name: "api",
  sourceMode: "public_url",
  selectedAccount: "",
  selectedRepo: "",
  gitBranch: "main",
  publicGitUrl: "https://github.com/acme/api",
  dockerImage: "",
  upstream: "",
  domain: "",
  targetNode: "node-1",
}

function problems(overrides: Record<string, unknown>) {
  const result = serviceSchema.safeParse({ ...valid, ...overrides })
  if (result.success) return []
  return result.error.issues.map((issue) => String(issue.path[0]))
}

describe("create service validation", () => {
  it("accepts a public git service", () => {
    expect(problems({})).toEqual([])
  })

  it("an image needs no GitHub account or repository", () => {
    expect(
      problems({
        type: SERVICE_TYPE.IMAGE,
        sourceMode: "github",
        dockerImage: "nginx:alpine",
      })
    ).toEqual([])
  })

  it("an external service needs only an address without a path", () => {
    const at = (upstream: string) =>
      problems({ type: SERVICE_TYPE.EXTERNAL, publicGitUrl: "", upstream })
    expect(at("https://panel.example.com")).toEqual([])
    expect(at("http://192.168.1.20:8080/")).toEqual([])
    for (const bad of ["", "panel.example.com", "https://a.example.com/x"]) {
      expect(at(bad)).toEqual(["upstream"])
    }
  })

  it("an image without a reference is rejected", () => {
    expect(problems({ type: SERVICE_TYPE.IMAGE })).toEqual(["dockerImage"])
  })

  it("the GitHub source asks for an account and a repository", () => {
    expect(problems({ sourceMode: "github" })).toEqual([
      "selectedAccount",
      "selectedRepo",
    ])
  })

  it("a public URL source checks the URL and branch", () => {
    expect(problems({ publicGitUrl: "not a url", gitBranch: "" })).toEqual([
      "publicGitUrl",
      "gitBranch",
    ])
  })

  // #396: the catalog is gone, so Compose comes from a repository like the rest.
  it("Compose has no template source", () => {
    expect(
      problems({ type: SERVICE_TYPE.COMPOSE, sourceMode: "template" })
    ).toEqual(["sourceMode"])
    expect(problems({ type: SERVICE_TYPE.COMPOSE })).toEqual([])
  })

  it("a missing node and a name without letters are reported", () => {
    expect(problems({ targetNode: "", name: "--" })).toEqual([
      "name",
      "targetNode",
    ])
  })
})

describe("create service helpers", () => {
  it("builds a slug from a name", () => {
    expect(slugify("My Auth  Gateway!")).toBe("my-auth-gateway")
    expect(slugify("--x--")).toBe("x")
  })

  it("selects the first node, or none", () => {
    expect(defaultTargetNode([{ id: "a" }, { id: "b" }])).toBe("a")
    expect(defaultTargetNode([])).toBe("")
  })
})

// #397: a created service runs nothing until someone deploys it.
describe("a service that was never deployed", () => {
  const status = (lastDeployment?: { status: string }) =>
    adaptService({
      id: "s",
      projectId: "p",
      nodeId: "n",
      name: "api",
      slug: "api",
      type: "image",
      status: "not_deployed",
      ports: [3000],
      domains: [],
      lastDeployment,
    } as unknown as ApiService).status

  it("says so instead of stopped", () => {
    expect(status()).toBe(SERVICE_STATUS.NOT_DEPLOYED)
    expect(status({ status: "cancelled" })).toBe(SERVICE_STATUS.NOT_DEPLOYED)
  })

  it("shows its first deploy while that runs", () => {
    expect(status({ status: "building" })).toBe(SERVICE_STATUS.DEPLOYING)
  })
})
