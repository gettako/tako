"use client"

import * as React from "react"
import { FolderPlus } from "lucide-react"
import { z } from "zod"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { useCreateProject } from "@/hooks/use-projects"
import { useZodForm } from "@/hooks/use-zod-form"
import { PROJECT_ENVIRONMENT, ProjectEnvironment } from "@/types/platform"

export const projectFieldsSchema = z.object({
  name: z
    .string()
    .trim()
    .min(2, "Project name must be at least 2 characters.")
    .max(64, "Project name must be 64 characters or fewer."),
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
  environment: z.enum([
    PROJECT_ENVIRONMENT.PRODUCTION,
    PROJECT_ENVIRONMENT.STAGING,
    PROJECT_ENVIRONMENT.PREVIEW,
  ]),
})

export const ENVIRONMENT_OPTIONS: SelectOption[] = [
  {
    value: PROJECT_ENVIRONMENT.PRODUCTION,
    label: "Production",
    description: "Environment label for this project",
  },
  {
    value: PROJECT_ENVIRONMENT.STAGING,
    label: "Staging",
    description: "Environment label for this project",
  },
  {
    value: PROJECT_ENVIRONMENT.PREVIEW,
    label: "Preview",
    description: "Environment label for this project",
  },
]

export function CreateProjectDialog({
  children,
  open,
  onOpenChange,
}: {
  children?: React.ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const createProjectMutation = useCreateProject()
  const [internalOpen, setInternalOpen] = React.useState(false)
  const isControlled = open !== undefined
  const isOpen = isControlled ? open : internalOpen
  const setIsOpen = isControlled ? onOpenChange! : setInternalOpen

  const [name, setName] = React.useState("")
  const [slug, setSlug] = React.useState("")
  const [description, setDescription] = React.useState("")
  const [environment, setEnvironment] = React.useState<ProjectEnvironment>(
    PROJECT_ENVIRONMENT.PRODUCTION
  )
  const [submitError, setSubmitError] = React.useState<string | null>(null)
  const { errors, validate, clearError } = useZodForm(projectFieldsSchema)

  const handleNameChange = (val: string) => {
    setName(val)
    clearError("name")
    clearError("slug")
    setSlug(
      val
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/(^-|-$)/g, "")
    )
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (createProjectMutation.isPending) return
    const valid = validate({
      name,
      slug,
      description,
      environment,
    })
    if (!valid) return

    setSubmitError(null)
    try {
      await createProjectMutation.mutateAsync({
        name: name.trim(),
        slug: slug || name.trim().toLowerCase(),
        description: description.trim(),
        environment,
      })
    } catch (err) {
      setSubmitError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to create project."
      )
      return
    }
    setName("")
    setSlug("")
    setDescription("")
    setIsOpen(false)
  }

  return (
    <Dialog open={isOpen} onOpenChange={setIsOpen}>
      {children && <DialogTrigger render={children as React.ReactElement} />}
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <FolderPlus className="size-4 shrink-0 text-primary" />
            <span>Create Project</span>
          </DialogTitle>
          <DialogDescription>
            Group related services under one project. Each service picks its own
            target node when it is created.
          </DialogDescription>
        </DialogHeader>

        <form
          id="create-project-form"
          onSubmit={handleCreate}
          noValidate
          className="space-y-4 py-2"
        >
          <FieldGroup className="gap-3">
            <Field data-invalid={Boolean(errors.name)}>
              <FieldLabel className="text-xs">Project Name</FieldLabel>
              <Input
                required
                placeholder="e.g. Identity Services"
                value={name}
                onChange={(e) => handleNameChange(e.target.value)}
                aria-invalid={Boolean(errors.name)}
                aria-describedby={
                  errors.name ? "create-project-name-error" : undefined
                }
                className="text-xs"
              />
              <FieldError id="create-project-name-error" className="text-xs">
                {errors.name}
              </FieldError>
            </Field>

            <Field data-invalid={Boolean(errors.slug)}>
              <FieldLabel className="text-xs">Identifier / Slug</FieldLabel>
              <Input
                required
                placeholder="identity-services"
                value={slug}
                onChange={(e) => {
                  setSlug(e.target.value)
                  clearError("slug")
                }}
                aria-invalid={Boolean(errors.slug)}
                aria-describedby={
                  errors.slug ? "create-project-slug-error" : undefined
                }
                className="font-mono text-xs"
              />
              <FieldError id="create-project-slug-error" className="text-xs">
                {errors.slug}
              </FieldError>
            </Field>

            <Field data-invalid={Boolean(errors.description)}>
              <FieldLabel className="text-xs">Description</FieldLabel>
              <Input
                placeholder="What this project is for"
                value={description}
                onChange={(e) => {
                  setDescription(e.target.value)
                  clearError("description")
                }}
                aria-invalid={Boolean(errors.description)}
                aria-describedby={
                  errors.description
                    ? "create-project-description-error"
                    : undefined
                }
                className="text-xs"
              />
              <FieldError
                id="create-project-description-error"
                className="text-xs"
              >
                {errors.description}
              </FieldError>
            </Field>

            <Field data-invalid={Boolean(errors.environment)}>
              <FieldLabel className="text-xs">Environment</FieldLabel>
              <SearchableSelect
                value={environment}
                onChange={(val) => {
                  setEnvironment(val as ProjectEnvironment)
                  clearError("environment")
                }}
                options={ENVIRONMENT_OPTIONS}
                placeholder="Select environment..."
                searchPlaceholder="Filter environment..."
              />
              <FieldError
                id="create-project-environment-error"
                className="text-xs"
              >
                {errors.environment}
              </FieldError>
            </Field>
          </FieldGroup>
        </form>

        {submitError && (
          <div
            role="alert"
            className="border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
          >
            {submitError}
          </div>
        )}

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
            form="create-project-form"
            size="sm"
            disabled={createProjectMutation.isPending}
          >
            {createProjectMutation.isPending ? "Creating..." : "Create Project"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
