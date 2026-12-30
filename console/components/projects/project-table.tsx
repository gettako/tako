"use client"

import * as React from "react"
import Link from "next/link"
import { FolderIcon } from "@phosphor-icons/react"

import { ProjectHealthIcon } from "@/components/projects/project-health-icon"
import { projectActions } from "@/components/projects/project-actions"
import { RowActions } from "@/components/ui/actions-menu"
import { Project } from "@/types/platform"

interface ProjectTableProps {
  projects: Project[]
  onEdit: (project: Project) => void
  onDelete: (project: Project) => void
}

export function ProjectTable({
  projects,
  onEdit,
  onDelete,
}: ProjectTableProps) {
  return (
    <div className="tk-enter overflow-x-auto border border-border bg-card">
      <table className="w-full text-left text-xs">
        <thead className="border-b border-border tk-label text-muted-foreground">
          <tr>
            <th className="px-4 py-3">Project</th>
            <th className="hidden px-4 py-3 md:table-cell">Environment</th>
            <th className="hidden px-4 py-3 sm:table-cell">Services</th>
            <th className="px-4 py-3">Status</th>
            <th className="hidden px-4 py-3 md:table-cell">Updated</th>
            <th className="px-4 py-3 text-right">Actions</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {projects.map((project) => (
            <tr
              key={project.id}
              className="transition-colors hover:bg-muted/20"
            >
              <td
                className="px-4 py-3 font-medium"
                aria-label={`Project ${project.name}`}
              >
                <div className="flex items-center gap-2.5">
                  <div className="flex size-7 shrink-0 items-center justify-center text-foreground">
                    <FolderIcon className="size-3.5 text-primary" />
                  </div>
                  <div>
                    <Link
                      href={`/projects/${project.id}`}
                      className="font-semibold text-foreground hover:underline"
                    >
                      {project.name}
                    </Link>
                    <div className="font-mono text-xs text-muted-foreground">
                      {project.slug}
                    </div>
                  </div>
                </div>
              </td>

              <td className="hidden px-4 py-3 md:table-cell">
                <span className="border border-border bg-muted px-2 py-0.5 tk-label text-muted-foreground">
                  {project.environment}
                </span>
              </td>

              <td className="hidden px-4 py-3 font-mono text-foreground sm:table-cell">
                {project.servicesCount} services
              </td>

              <td className="px-4 py-3">
                <div className="flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
                  <ProjectHealthIcon project={project} />
                  <span className="text-foreground">
                    {project.healthyServicesCount}/{project.servicesCount}{" "}
                    healthy
                  </span>
                </div>
              </td>

              <td className="hidden px-4 py-3 font-mono text-muted-foreground md:table-cell">
                {project.updatedAt}
              </td>

              <td className="px-4 py-3 text-right whitespace-nowrap">
                <RowActions
                  name={project.name}
                  actions={projectActions(
                    () => onEdit(project),
                    () => onDelete(project)
                  )}
                />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
