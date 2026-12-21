import type { Metadata } from "next"

import { ProjectsView } from "@/components/projects/projects-view"

export const metadata: Metadata = {
  title: "Projects",
  description:
    "Projects group services, environments and deployments.",
}

export default function ProjectsPage() {
  return <ProjectsView />
}
