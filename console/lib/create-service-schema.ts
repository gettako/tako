import { z } from "zod"

import { isValidGitRepositoryUrl } from "@/lib/git"
import { SERVICE_TYPE } from "@/types/platform"

const portSchema = z
  .string()
  .trim()
  .regex(/^\d+$/, "Port must be a number.")
  .refine((value) => {
    const port = Number(value)
    return port >= 1 && port <= 65535
  }, "Port must be between 1 and 65535.")

function branchProblem(value: string): string | null {
  if (!value) return "Branch or ref is required."
  if (value.length > 255)
    return "Branch or ref must be 255 characters or fewer."
  if (!/^[A-Za-z0-9._/-]+$/.test(value)) {
    return "Use letters, numbers, dots, underscores, hyphens, or slashes."
  }
  if (value.startsWith("/") || value.endsWith("/") || value.includes("..")) {
    return "Enter a valid branch or tag name."
  }
  return null
}

function rootDirectoryProblem(value: string): string | null {
  if (!value) return "Build path is required."
  if (!value.startsWith("/")) return "Path must start with /."
  if (value.includes("..")) {
    return "Path cannot contain parent directory segments."
  }
  return null
}

// The source fields only apply to some deploy types and source methods, so
// they are checked in superRefine instead of being required unconditionally.
export const serviceSchema = z
  .object({
    type: z.enum([
      SERVICE_TYPE.DOCKERFILE,
      SERVICE_TYPE.IMAGE,
      SERVICE_TYPE.COMPOSE,
    ]),
    name: z
      .string()
      .trim()
      .min(2, "Service name must be at least 2 characters.")
      .max(63, "Service name must be 63 characters or fewer."),
    slug: z
      .string()
      .trim()
      .min(1, "Identifier is required.")
      .max(63, "Identifier must be 63 characters or fewer.")
      .regex(
        /^[a-z0-9]+(?:-[a-z0-9]+)*$/,
        "Use lowercase letters, numbers, and single hyphens only."
      ),
    description: z
      .string()
      .trim()
      .max(240, "Description must be 240 characters or fewer."),
    sourceMode: z.enum(["github", "public_url", "template"]),
    selectedAccount: z.string().trim(),
    selectedRepo: z.string().trim(),
    gitBranch: z.string().trim(),
    publicGitUrl: z.string().trim(),
    dockerImage: z.string().trim(),
    domainsInput: z.string().trim(),
    rootDirectory: z.string().trim(),
    selectedComposeTemplate: z.string().trim(),
    targetNode: z.string().trim().min(1, "Select a target node."),
    cpuLimit: z
      .number()
      .min(0.1, "CPU limit must be at least 0.1 vCPU.")
      .max(32, "CPU limit must be 32 vCPU or fewer."),
    cpuReservation: z
      .number()
      .min(0.05, "CPU reservation must be at least 0.05 vCPU."),
    memoryLimitMb: z
      .number()
      .int()
      .min(64, "Memory limit must be at least 64 MB.")
      .max(65536, "Memory limit must be 65536 MB or fewer."),
    memoryReservationMb: z
      .number()
      .int()
      .min(32, "Memory reservation must be at least 32 MB."),
    hostPort: portSchema,
    containerPort: portSchema,
    replicas: z
      .number()
      .int()
      .min(1, "Replicas must be at least 1.")
      .max(16, "Replicas must be 16 or fewer."),
    restartPolicy: z.enum(["always", "unless-stopped", "on-failure"]),
    envVars: z
      .array(z.object({ key: z.string(), value: z.string() }))
      .superRefine((variables, context) => {
        const seen = new Set<string>()

        variables.forEach((variable, index) => {
          const key = variable.key.trim()
          if (!key) return

          if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) {
            context.addIssue({
              code: "custom",
              path: [index, "key"],
              message: "Use letters, numbers, and underscores only.",
            })
          }

          const normalized = key.toUpperCase()
          if (seen.has(normalized)) {
            context.addIssue({
              code: "custom",
              path: [index, "key"],
              message: "Duplicate environment variable key.",
            })
          }
          seen.add(normalized)
        })
      }),
  })
  .superRefine((values, context) => {
    const fail = (path: string, message: string) =>
      context.addIssue({ code: "custom", path: [path], message })

    if (values.type === SERVICE_TYPE.IMAGE) {
      if (!values.dockerImage) {
        fail("dockerImage", "Container image reference is required.")
      } else if (/\s/.test(values.dockerImage)) {
        fail("dockerImage", "Image reference cannot contain spaces.")
      }
    } else {
      if (values.sourceMode === "github") {
        if (!values.selectedAccount) {
          fail("selectedAccount", "Select a GitHub account.")
        }
        if (!values.selectedRepo) fail("selectedRepo", "Select a repository.")
      }

      if (values.sourceMode === "public_url") {
        if (!values.publicGitUrl) {
          fail("publicGitUrl", "Public repository URL is required.")
        } else if (!isValidGitRepositoryUrl(values.publicGitUrl)) {
          fail(
            "publicGitUrl",
            "Enter a valid Git repository URL (https://, http://, ssh://, or git@host:owner/repo.git)."
          )
        }
      }

      if (values.sourceMode !== "template") {
        const branch = branchProblem(values.gitBranch)
        if (branch) fail("gitBranch", branch)
        const root = rootDirectoryProblem(values.rootDirectory)
        if (root) fail("rootDirectory", root)
      } else if (
        values.type === SERVICE_TYPE.COMPOSE &&
        !values.selectedComposeTemplate
      ) {
        fail("selectedComposeTemplate", "Select a compose template.")
      }
    }

    if (values.cpuReservation > values.cpuLimit) {
      fail("cpuReservation", "Reservation cannot exceed the CPU limit.")
    }

    if (values.memoryReservationMb > values.memoryLimitMb) {
      fail("memoryReservationMb", "Reservation cannot exceed the memory limit.")
    }
  })
