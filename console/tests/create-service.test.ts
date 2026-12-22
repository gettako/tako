import { describe, expect, it } from "bun:test"

import {
  advancedHasProblem,
  advancedSummary,
  defaultTargetNode,
  formatMemory,
  slugify,
  sourceModeForType,
  sourceModesFor,
} from "../lib/create-service"
import { serviceSchema } from "../lib/create-service-schema"
import { SERVICE_TYPE } from "../types/platform"

const valid = {
  type: SERVICE_TYPE.DOCKERFILE,
  name: "api",
  slug: "api",
  description: "",
  sourceMode: "public_url",
  selectedAccount: "",
  selectedRepo: "",
  gitBranch: "main",
  publicGitUrl: "https://github.com/acme/api",
  dockerImage: "",
  domainsInput: "",
  rootDirectory: "/",
  selectedComposeTemplate: "web-redis",
  targetNode: "node-1",
  cpuLimit: 1,
  cpuReservation: 0.25,
  memoryLimitMb: 1024,
  memoryReservationMb: 256,
  hostPort: "8080",
  containerPort: "8080",
  replicas: 1,
  restartPolicy: "unless-stopped",
  envVars: [],
}

function problems(overrides: Record<string, unknown>) {
  const result = serviceSchema.safeParse({ ...valid, ...overrides })
  if (result.success) return []
  return result.error.issues.map((issue) => String(issue.path[0]))
}

describe("create service validation", () => {
  it("accepts a public git service with an empty environment", () => {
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

  it("an image without a reference is rejected", () => {
    expect(problems({ type: SERVICE_TYPE.IMAGE })).toEqual(["dockerImage"])
  })

  it("the GitHub source asks for an account and a repository", () => {
    expect(problems({ sourceMode: "github" })).toEqual([
      "selectedAccount",
      "selectedRepo",
    ])
  })

  it("a public URL source checks the URL, branch and build path", () => {
    expect(
      problems({ publicGitUrl: "not a url", gitBranch: "", rootDirectory: "x" })
    ).toEqual(["publicGitUrl", "gitBranch", "rootDirectory"])
  })

  it("a compose template needs no branch or build path", () => {
    expect(
      problems({
        type: SERVICE_TYPE.COMPOSE,
        sourceMode: "template",
        gitBranch: "",
        rootDirectory: "",
      })
    ).toEqual([])
  })

  it("a reservation above its limit is rejected", () => {
    expect(problems({ cpuReservation: 2, memoryReservationMb: 4096 })).toEqual([
      "cpuReservation",
      "memoryReservationMb",
    ])
  })

  it("a missing node and duplicate env keys are reported", () => {
    expect(
      problems({
        targetNode: "",
        envVars: [
          { key: "A", value: "1" },
          { key: "a", value: "2" },
        ],
      })
    ).toEqual(["targetNode", "envVars"])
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

  it("offers stack templates only for Compose", () => {
    expect(sourceModesFor(SERVICE_TYPE.COMPOSE)).toContain("template")
    expect(sourceModesFor(SERVICE_TYPE.DOCKERFILE)).not.toContain("template")
    expect(sourceModesFor(SERVICE_TYPE.IMAGE)).toEqual([])
    expect(sourceModeForType("template", SERVICE_TYPE.DOCKERFILE)).toBe(
      "github"
    )
    expect(sourceModeForType("template", SERVICE_TYPE.COMPOSE)).toBe("template")
    expect(sourceModeForType("public_url", SERVICE_TYPE.DOCKERFILE)).toBe(
      "public_url"
    )
  })

  it("opens Advanced only when a field inside it has a problem", () => {
    expect(advancedHasProblem({ name: "x", dockerImage: "y" })).toBe(false)
    expect(advancedHasProblem({ cpuReservation: "x" })).toBe(true)
    expect(advancedHasProblem({ "envVars.0.key": "x" })).toBe(true)
    expect(advancedHasProblem({ targetNode: "x" })).toBe(true)
    expect(advancedHasProblem({}, [null, "Volume path is invalid."])).toBe(true)
    expect(advancedHasProblem({}, [null, null])).toBe(false)
  })

  it("formats memory and the folded summary", () => {
    expect(formatMemory(512)).toBe("512 MB")
    expect(formatMemory(1024)).toBe("1 GB")
    expect(formatMemory(1536)).toBe("1.5 GB")
    expect(
      advancedSummary({
        type: SERVICE_TYPE.DOCKERFILE,
        cpuLimit: 1,
        memoryLimitMb: 1024,
        containerPort: "8080",
        replicas: 1,
        envVars: [
          { key: "PORT", value: "8080" },
          { key: "", value: "" },
        ],
        volumes: [],
        extraPortMappings: [],
      })
    ).toBe("1 vCPU · 1 GB · port 8080 · 1 env var")
  })
})
