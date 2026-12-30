import { z } from "zod"

import { slugify } from "@/lib/create-service"
import { isValidGitRepositoryUrl } from "@/lib/git"
import { SERVICE_TYPE } from "@/types/platform"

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

// The source fields only apply to some deploy types and source methods, so
// they are checked in superRefine instead of being required unconditionally.
export const serviceSchema = z
  .object({
    type: z.enum([
      SERVICE_TYPE.DOCKERFILE,
      SERVICE_TYPE.IMAGE,
      SERVICE_TYPE.COMPOSE,
      SERVICE_TYPE.EXTERNAL,
    ]),
    name: z
      .string()
      .trim()
      .min(2, "Service name must be at least 2 characters.")
      .max(63, "Service name must be 63 characters or fewer.")
      .refine(
        (name) => slugify(name) !== "",
        "Use at least one letter or number."
      ),
    sourceMode: z.enum(["github", "public_url"]),
    selectedAccount: z.string().trim(),
    selectedRepo: z.string().trim(),
    gitBranch: z.string().trim(),
    publicGitUrl: z.string().trim(),
    dockerImage: z.string().trim(),
    upstream: z.string().trim(),
    domain: z.string().trim(),
    targetNode: z.string().trim().min(1, "Select a target node."),
  })
  .superRefine((values, context) => {
    const fail = (path: string, message: string) =>
      context.addIssue({ code: "custom", path: [path], message })

    if (values.type === SERVICE_TYPE.EXTERNAL) {
      if (!/^https?:\/\/[^/\s]+\/?$/i.test(values.upstream)) {
        fail(
          "upstream",
          "Enter an address such as https://panel.example.com or http://192.168.1.20:8080."
        )
      }
    } else if (values.type === SERVICE_TYPE.IMAGE) {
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

      const branch = branchProblem(values.gitBranch)
      if (branch) fail("gitBranch", branch)
    }
  })
