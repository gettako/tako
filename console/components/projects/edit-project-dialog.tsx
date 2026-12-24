"use client"

import * as React from "react"
import { PencilSimpleIcon } from "@phosphor-icons/react"

import {
  ENVIRONMENT_OPTIONS,
  projectFieldsSchema,
} from "@/components/projects/create-project-dialog"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { useUpdateProject } from "@/hooks/use-projects"
import { useZodForm } from "@/hooks/use-zod-form"
import type { Project, ProjectEnvironment } from "@/types/platform"

export function EditProjectDialog({
  project,
  open,
  onOpenChange,
}: {
  project: Project | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const updateProject = useUpdateProject()
  const { errors, validate, clearError } = useZodForm(projectFieldsSchema)
  const [name, setName] = React.useState("")
  const [slug, setSlug] = React.useState("")
  const [description, setDescription] = React.useState("")
  const [environment, setEnvironment] =
    React.useState<ProjectEnvironment>("production")
  const [serverError, setServerError] = React.useState<string | null>(null)

  React.useEffect(() => {
    if (!open || !project) return
    setName(project.name)
    setSlug(project.slug)
    setDescription(project.description)
    setEnvironment(project.environment)
    setServerError(null)
  }, [open, project])

  const handleSave = (e: React.FormEvent) => {
    e.preventDefault()
    if (!project) return
    const valid = validate({ name, slug, description, environment })
    if (!valid) return

    setServerError(null)
    updateProject.mutate(
      { id: project.id, input: valid },
      {
        onSuccess: () => onOpenChange(false),
        onError: (error) =>
          setServerError(
            error instanceof Error ? error.message : "Could not save project."
          ),
      }
    )
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <PencilSimpleIcon className="size-4 shrink-0 text-primary" />
            <span className="min-w-0 break-words">Edit Project</span>
          </DialogTitle>
        </DialogHeader>

        <form
          id="edit-project-form"
          onSubmit={handleSave}
          noValidate
          className="space-y-4 py-2"
        >
          <FieldGroup className="gap-3">
            <Field data-invalid={Boolean(errors.name)}>
              <FieldLabel className="text-xs">Project Name</FieldLabel>
              <Input
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  clearError("name")
                }}
                aria-invalid={Boolean(errors.name)}
                className="text-xs"
              />
              <FieldError className="text-xs">{errors.name}</FieldError>
            </Field>

            <Field data-invalid={Boolean(errors.slug || serverError)}>
              <FieldLabel className="text-xs">Identifier / Slug</FieldLabel>
              <Input
                value={slug}
                onChange={(e) => {
                  setSlug(e.target.value)
                  clearError("slug")
                  setServerError(null)
                }}
                aria-invalid={Boolean(errors.slug || serverError)}
                className="font-mono text-xs"
              />
              <FieldError className="text-xs">
                {errors.slug || serverError}
              </FieldError>
            </Field>

            <Field data-invalid={Boolean(errors.description)}>
              <FieldLabel className="text-xs">Description</FieldLabel>
              <Input
                value={description}
                onChange={(e) => {
                  setDescription(e.target.value)
                  clearError("description")
                }}
                aria-invalid={Boolean(errors.description)}
                className="text-xs"
              />
              <FieldError className="text-xs">{errors.description}</FieldError>
            </Field>

            <Field>
              <FieldLabel className="text-xs">Environment</FieldLabel>
              <SearchableSelect
                value={environment}
                onChange={(val) => setEnvironment(val as ProjectEnvironment)}
                options={ENVIRONMENT_OPTIONS}
                placeholder="Select environment..."
              />
            </Field>
          </FieldGroup>
        </form>

        <DialogFooter className="gap-2 sm:gap-3">
          <DialogClose
            render={
              <Button variant="outline" size="sm">
                Cancel
              </Button>
            }
          />
          <Button
            type="submit"
            form="edit-project-form"
            size="sm"
            disabled={updateProject.isPending}
          >
            {updateProject.isPending ? "Saving..." : "Save"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
