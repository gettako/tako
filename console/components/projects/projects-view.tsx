"use client"

import * as React from "react"
import { PageHeader } from "@/components/layout/page-header"
import {
  FolderIcon,
  MagnifyingGlassIcon,
  PlusIcon,
} from "@phosphor-icons/react"

import { CreateProjectDialog } from "@/components/projects/create-project-dialog"
import { EditProjectDialog } from "@/components/projects/edit-project-dialog"
import { DeleteProjectDialog } from "@/components/projects/delete-project-dialog"
import { ProjectCard } from "@/components/projects/project-card"
import { ProjectTable } from "@/components/projects/project-table"
import { EmptyState } from "@/components/ui/empty-state"
import { Input } from "@/components/ui/input"
import { ViewModeToggle } from "@/components/ui/view-mode-toggle"
import { useProjects, useDeleteProject } from "@/hooks/use-projects"
import { usePlatformData } from "@/context/platform-data-context"
import { Project } from "@/types/platform"

export function ProjectsView() {
  const { data: projects = [], isPending, isError } = useProjects()
  const deleteProjectMutation = useDeleteProject()
  const { projectsViewMode, setProjectsViewMode } = usePlatformData()

  const deleteProject = async (id: string) => {
    await deleteProjectMutation.mutateAsync(id)
  }

  const [createProjectOpen, setCreateProjectOpen] = React.useState(false)
  const [projectToEdit, setProjectToEdit] = React.useState<Project | null>(null)
  const [projectToDelete, setProjectToDelete] = React.useState<Project | null>(
    null
  )
  const [searchQuery, setSearchQuery] = React.useState("")

  const filteredProjects = projects.filter(
    (p) =>
      p.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
      p.slug.toLowerCase().includes(searchQuery.toLowerCase()) ||
      p.description.toLowerCase().includes(searchQuery.toLowerCase())
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title="Projects"
        description="Projects group services, environments and deployments."
        primary={{
          label: "Create Project",
          icon: PlusIcon,
          onClick: () => setCreateProjectOpen(true),
        }}
      />

      {/* Toolbar: Search + View Toggle */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="relative max-w-sm flex-1">
          <MagnifyingGlassIcon className="absolute top-2.5 left-2.5 size-4 text-muted-foreground" />
          <Input
            placeholder="Search..."
            aria-label="Search projects"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="border-border pl-9"
          />
        </div>

        <div className="flex items-center justify-between gap-3">
          <span className="font-mono text-xs text-muted-foreground">
            Showing {filteredProjects.length} of {projects.length} projects
          </span>
          <ViewModeToggle
            mode={projectsViewMode}
            onModeChange={setProjectsViewMode}
          />
        </div>
      </div>

      {/* Loading state */}
      {isPending ? (
        <div className="tk-enter flex h-64 items-center justify-center border border-border bg-card">
          <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span className="size-2 animate-pulse bg-emerald-500" />
            Loading projects...
          </div>
        </div>
      ) : isError ? (
        <EmptyState
          icon={FolderIcon}
          title="Failed to Load Projects"
          description="Could not connect to the cluster to retrieve projects."
        />
      ) : projects.length === 0 ? (
        <EmptyState
          icon={FolderIcon}
          title="No Projects Configured"
          description="Projects group services and their environment variables, and deploy them to your nodes."
          actionLabel="Create First Project"
          onAction={() => setCreateProjectOpen(true)}
        />
      ) : filteredProjects.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No Matching Projects Found"
          description={`No projects matched "${searchQuery}". Try a different keyword.`}
          actionLabel="Clear Filter"
          onAction={() => setSearchQuery("")}
        />
      ) : projectsViewMode === "grid" ? (
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
          {filteredProjects.map((project) => (
            <ProjectCard
              key={project.id}
              project={project}
              onEdit={setProjectToEdit}
              onDelete={setProjectToDelete}
            />
          ))}
        </div>
      ) : (
        <ProjectTable
          projects={filteredProjects}
          onEdit={setProjectToEdit}
          onDelete={setProjectToDelete}
        />
      )}

      <CreateProjectDialog
        open={createProjectOpen}
        onOpenChange={setCreateProjectOpen}
      />
      <EditProjectDialog
        project={projectToEdit}
        open={!!projectToEdit}
        onOpenChange={(open) => !open && setProjectToEdit(null)}
      />
      <DeleteProjectDialog
        project={projectToDelete}
        open={!!projectToDelete}
        onOpenChange={(open) => !open && setProjectToDelete(null)}
        onConfirm={deleteProject}
      />
    </div>
  )
}
