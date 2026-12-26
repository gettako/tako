"use client"

import * as React from "react"
import Link from "next/link"
import { PageHeader } from "@/components/layout/page-header"
import {
  ArrowLeftIcon,
  FolderIcon,
  MagnifyingGlassIcon,
  PencilSimpleIcon,
  StackIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { DeleteServiceDialog } from "@/components/services/delete-service-dialog"
import { EditProjectDialog } from "@/components/projects/edit-project-dialog"
import { DeleteProjectDialog } from "@/components/projects/delete-project-dialog"
import { CreateServiceDialog } from "@/components/services/create-service-dialog"
import { CreateServiceDropdown } from "@/components/services/create-service-dropdown"
import { ServiceCard } from "@/components/services/service-card"
import { ServiceTable } from "@/components/services/service-table"
import { EmptyState } from "@/components/ui/empty-state"
import { FilterBar } from "@/components/ui/filter-bar"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { ViewModeToggle } from "@/components/ui/view-mode-toggle"
import { useProject, useDeleteProject } from "@/hooks/use-projects"
import { usePlatformData } from "@/context/platform-data-context"
import { cn } from "@/lib/utils"
import {
  SERVICE_STATUS,
  SERVICE_TYPE,
  type ServiceType,
} from "@/types/platform"

interface ProjectServicesViewProps {
  projectId: string
}

export function ProjectServicesView({ projectId }: ProjectServicesViewProps) {
  const { data: projectQuery, isPending: isProjectPending } =
    useProject(projectId)
  const deleteProjectMutation = useDeleteProject()
  const {
    projects,
    services,
    servicesViewMode,
    setServicesViewMode,
    refreshServices,
  } = usePlatformData()

  React.useEffect(() => {
    void refreshServices().catch(() => {})
  }, [projectId, refreshServices])

  const project = projectQuery || projects.find((p) => p.id === projectId)
  const projectServices = services.filter((s) => s.projectId === projectId)

  const [serviceToDelete, setServiceToDelete] = React.useState<string | null>(
    null
  )

  const deleteProject = async (id: string) => {
    await deleteProjectMutation.mutateAsync(id)
  }

  const [createServiceOpen, setCreateServiceOpen] = React.useState(false)
  const [deleteDialogOpen, setDeleteDialogOpen] = React.useState(false)
  const [editDialogOpen, setEditDialogOpen] = React.useState(false)
  const [createServiceType, setCreateServiceType] = React.useState<ServiceType>(
    SERVICE_TYPE.DOCKERFILE
  )
  const [searchQuery, setSearchQuery] = React.useState("")
  const [statusFilter, setStatusFilter] = React.useState<string>("all")

  const statusOptions = [
    { value: "all", label: "All statuses", badge: `${projectServices.length}` },
    ...[
      { value: SERVICE_STATUS.RUNNING, label: "Running" },
      { value: SERVICE_STATUS.DEPLOYING, label: "Deploying" },
      { value: SERVICE_STATUS.FAILED, label: "Failed" },
      { value: SERVICE_STATUS.MAINTENANCE, label: "Maintenance" },
      { value: SERVICE_STATUS.STOPPED, label: "Stopped" },
      { value: SERVICE_STATUS.NOT_DEPLOYED, label: "Not deployed" },
    ]
      .map((option) => ({
        ...option,
        badge: `${projectServices.filter((s) => s.status === option.value).length}`,
      }))
      .filter(({ value, badge }) => badge !== "0" || value === statusFilter),
  ]
  const totalContainers = React.useMemo(
    () =>
      projectServices
        .filter((s) => s.status !== SERVICE_STATUS.NOT_DEPLOYED)
        .reduce((acc, s) => acc + (s.containers?.length || 1), 0),
    [projectServices]
  )
  const uniqueNodesCount = React.useMemo(
    () =>
      new Set(projectServices.map((s) => s.targetNodeId).filter(Boolean)).size,
    [projectServices]
  )

  const filteredServices = projectServices.filter((s) => {
    const matchesSearch =
      s.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
      s.slug.toLowerCase().includes(searchQuery.toLowerCase()) ||
      s.type.toLowerCase().includes(searchQuery.toLowerCase()) ||
      s.targetNodeId.toLowerCase().includes(searchQuery.toLowerCase())
    const matchesStatus = statusFilter === "all" || s.status === statusFilter

    return matchesSearch && matchesStatus
  })

  if (!project) {
    if (isProjectPending) {
      return (
        <div className="tk-enter flex h-64 items-center justify-center border border-border bg-card">
          <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span className="size-2 animate-pulse bg-emerald-500" />
            Loading project...
          </div>
        </div>
      )
    }

    return (
      <div className="space-y-6">
        <Link
          href="/projects"
          className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
        >
          <ArrowLeftIcon className="size-3.5" />
          <span>Back to Projects</span>
        </Link>
        <EmptyState
          icon={FolderIcon}
          title="Project Not Found"
          description="The requested project was not found. It may have been deleted."
          actionLabel="View All Projects"
          onAction={() => window.location.assign("/projects")}
        />
      </div>
    )
  }

  const envStyles = {
    production:
      "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border-emerald-500/20",
    staging:
      "bg-amber-500/10 text-amber-600 dark:text-amber-400 border-amber-500/20",
    preview:
      "bg-blue-500/10 text-blue-600 dark:text-blue-400 border-blue-500/20",
  }[project.environment]

  return (
    <div className="space-y-6">
      <PageHeader
        title={project.name}
        description={project.description}
        badge={
          <span className={cn("border px-2 py-0.5 tk-label", envStyles)}>
            {project.environment}
          </span>
        }
        secondaryInMenu
        secondary={[
          {
            label: "Edit project",
            icon: PencilSimpleIcon,
            onClick: () => setEditDialogOpen(true),
          },
          {
            label: "Delete project",
            icon: TrashIcon,
            onClick: () => setDeleteDialogOpen(true),
            destructive: true,
          },
        ]}
        primarySlot={
          <CreateServiceDropdown
            onSelectType={(type) => {
              setCreateServiceType(type)
              setCreateServiceOpen(true)
            }}
          />
        }
      />

      {projectServices.length > 0 && (
        <FilterBar
          searchLabel="Search services"
          search={searchQuery}
          onSearch={setSearchQuery}
          activeCount={Number(statusFilter !== "all")}
          result={
            searchQuery || statusFilter !== "all"
              ? `${filteredServices.length} of ${projectServices.length}`
              : undefined
          }
          end={
            <>
              <span className="hidden text-xs text-muted-foreground lg:inline">
                {totalContainers}{" "}
                {totalContainers === 1 ? "container" : "containers"} on{" "}
                {uniqueNodesCount} {uniqueNodesCount === 1 ? "node" : "nodes"}
              </span>
              <ViewModeToggle
                mode={servicesViewMode}
                onModeChange={setServicesViewMode}
              />
            </>
          }
        >
          <SearchableSelect
            aria-label="Filter services by status"
            value={statusFilter}
            onChange={setStatusFilter}
            options={statusOptions}
            className="w-44"
          />
        </FilterBar>
      )}

      {/* Empty State when no services exist */}
      {projectServices.length === 0 ? (
        <EmptyState
          icon={StackIcon}
          title="No Services in this Project"
          description="Deploy a Dockerfile, a container image or a Compose file."
          actionLabel="Create Service"
          onAction={() => setCreateServiceOpen(true)}
        />
      ) : filteredServices.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No Matching Services"
          description={
            statusFilter !== "all" || searchQuery
              ? `No services matched the active filter${searchQuery ? ` ("${searchQuery}")` : ""}. Check the query or reset filter.`
              : "No services found."
          }
          actionLabel="Reset Filters"
          onAction={() => {
            setSearchQuery("")
            setStatusFilter("all")
          }}
        />
      ) : servicesViewMode === "grid" ? (
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
          {filteredServices.map((service) => (
            <ServiceCard
              key={service.id}
              service={service}
              onDelete={setServiceToDelete}
            />
          ))}
        </div>
      ) : (
        <ServiceTable
          services={filteredServices}
          onDelete={setServiceToDelete}
        />
      )}

      <CreateServiceDialog
        projectId={project.id}
        open={createServiceOpen}
        onOpenChange={setCreateServiceOpen}
        initialType={createServiceType}
      />
      <DeleteServiceDialog
        service={services.find((s) => s.id === serviceToDelete) ?? null}
        onClose={() => setServiceToDelete(null)}
      />
      <EditProjectDialog
        project={project}
        open={editDialogOpen}
        onOpenChange={setEditDialogOpen}
      />
      <DeleteProjectDialog
        project={project}
        open={deleteDialogOpen}
        onOpenChange={setDeleteDialogOpen}
        onConfirm={async (id) => {
          await deleteProject(id)
          window.location.assign("/projects")
        }}
      />
    </div>
  )
}
