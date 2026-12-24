import { CheckCircle2, CircleAlert } from "lucide-react"

import type { Project } from "@/types/platform"

/** Green only when every service is healthy; nothing for a project without services. */
export function ProjectHealthIcon({ project }: { project: Project }) {
  if (project.servicesCount === 0) return null
  return project.healthyServicesCount >= project.servicesCount ? (
    <CheckCircle2 className="size-3.5 text-emerald-500" />
  ) : (
    <CircleAlert className="size-3.5 text-amber-500" />
  )
}
