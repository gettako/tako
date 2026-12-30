"use client"

import * as React from "react"
import Link from "next/link"
import { FolderIcon, StackIcon } from "@phosphor-icons/react"

import { ProjectHealthIcon } from "@/components/projects/project-health-icon"
import { projectActions } from "@/components/projects/project-actions"
import { ActionsMenu } from "@/components/ui/actions-menu"
import { Project } from "@/types/platform"

interface ProjectCardProps {
  project: Project
  onEdit: (project: Project) => void
  onDelete: (project: Project) => void
}

export function ProjectCard({ project, onEdit, onDelete }: ProjectCardProps) {
  return (
    <div className="tk-enter relative flex flex-col justify-between border border-border bg-card p-4.5 transition-colors hover:border-line-strong">
      <div className="min-w-0">
        {/* Header */}
        <div className="flex items-start justify-between gap-2.5">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className="flex size-8 shrink-0 items-center justify-center text-foreground">
              <FolderIcon className="size-4 text-primary" />
            </div>
            <div className="min-w-0 flex-1">
              <Link
                href={`/projects/${project.id}`}
                className="block truncate text-sm font-semibold text-foreground after:absolute after:inset-0 hover:underline"
                title={project.name}
              >
                {project.name}
              </Link>
              <div
                className="truncate font-mono text-xs text-muted-foreground"
                title={project.slug}
              >
                {project.slug}
              </div>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <span className="shrink-0 border border-border bg-muted px-2 py-0.5 tk-label text-muted-foreground">
              {project.environment}
            </span>
            <ActionsMenu
              label={`Actions for ${project.name}`}
              actions={projectActions(
                () => onEdit(project),
                () => onDelete(project)
              )}
            />
          </div>
        </div>

        {/* Description */}
        <p
          className="mt-2.5 line-clamp-1 text-xs text-muted-foreground"
          title={project.description}
        >
          {project.description}
        </p>

        {/* Metadata Metrics */}
        <div className="mt-3.5 flex items-center gap-2.5 font-mono text-xs">
          <div className="flex items-center gap-1.5 text-muted-foreground">
            <StackIcon className="size-3.5" />
            <span>Services:</span>
            <span className="font-semibold text-foreground">
              {project.servicesCount}
            </span>
          </div>

          <span className="text-muted-foreground/60">•</span>

          <div className="flex items-center gap-1.5 text-muted-foreground">
            <ProjectHealthIcon project={project} />
            <span>Healthy:</span>
            <span className="font-semibold text-foreground">
              {project.healthyServicesCount}/{project.servicesCount}
            </span>
          </div>
        </div>
      </div>

      {/* Footer */}
      <div className="mt-4 border-t border-border pt-3 font-mono text-xs text-muted-foreground">
        Updated {project.updatedAt}
      </div>
    </div>
  )
}
