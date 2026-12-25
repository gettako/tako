import type { ApiBackupStatus } from "@/lib/api"
import {
  SERVICE_STATUS,
  type ClusterDomainConfig,
  type ClusterNode,
  type CurrentUserProfile,
  type Project,
  type ProjectService,
} from "@/types/platform"

export type SetupStepId =
  | "node"
  | "project"
  | "service"
  | "deploy"
  | "domain"
  | "console"
  | "backups"
  | "two-factor"

export interface SetupStep {
  id: SetupStepId
  label: string
  done: boolean
}

interface SetupInput {
  nodes: Pick<ClusterNode, "id">[]
  projects: Pick<Project, "id">[]
  services: Pick<ProjectService, "status" | "domains">[]
  consoleDomain: Pick<ClusterDomainConfig, "domain">
  backups: Pick<ApiBackupStatus, "snapshot">
  user: Pick<CurrentUserProfile, "twoFactorEnabled">
}

/** What is left to set up, in the order to do it. Every answer is read from the cluster. */
export function setupSteps({
  nodes,
  projects,
  services,
  consoleDomain,
  backups,
  user,
}: SetupInput): SetupStep[] {
  const deployed = services.some(
    ({ status }) =>
      status === SERVICE_STATUS.RUNNING ||
      status === SERVICE_STATUS.MAINTENANCE ||
      status === SERVICE_STATUS.STOPPED
  )
  return [
    { id: "node", label: "Connect a node", done: nodes.length > 0 },
    { id: "project", label: "Create a project", done: projects.length > 0 },
    { id: "service", label: "Add a service", done: services.length > 0 },
    { id: "deploy", label: "Deploy a service", done: deployed },
    {
      id: "domain",
      label: "Add a domain to a service",
      done: services.some(({ domains }) => Boolean(domains?.length)),
    },
    {
      id: "console",
      label: "Set the console domain",
      done: Boolean(consoleDomain.domain),
    },
    {
      id: "backups",
      label: "Schedule backups",
      done: backups.snapshot.scheduled,
    },
    {
      id: "two-factor",
      label: "Turn on two-factor sign-in",
      done: user.twoFactorEnabled,
    },
  ]
}
