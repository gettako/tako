"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import {
  CubeIcon,
  FileCodeIcon,
  GlobeIcon,
  PackageIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { usePlatformData } from "@/context/platform-data-context"
import { useCreateService } from "@/hooks/use-services"
import { useZodForm } from "@/hooks/use-zod-form"
import {
  defaultTargetNode,
  groupReposByAccount,
  slugify,
  type CreateServiceForm,
} from "@/lib/create-service"
import { serviceSchema } from "@/lib/create-service-schema"
import { normalizeHost } from "@/lib/domain"
import { buildGitHubCloneUrl, normalizeRepositoryUrl } from "@/lib/git"
import {
  SERVICE_TYPE,
  type ProjectService,
  type ServiceType,
} from "@/types/platform"

import { DeployTypeTabs } from "./create-service/deploy-type-tabs"
import { ExternalSection } from "./create-service/external-section"
import { ServiceSection } from "./create-service/service-section"
import { SourceSection } from "./create-service/source-section"

const TYPE_COPY: Record<ServiceType, { title: string; description: string }> = {
  [SERVICE_TYPE.DOCKERFILE]: {
    title: "Create Application Service",
    description: "Built from the Dockerfile in a Git repository",
  },
  [SERVICE_TYPE.IMAGE]: {
    title: "Create Container Image Service",
    description: "A pre-built Docker or OCI image from a registry",
  },
  [SERVICE_TYPE.COMPOSE]: {
    title: "Create Docker Compose Stack",
    description:
      "Several containers, networks and volumes run from one Compose file",
  },
  [SERVICE_TYPE.EXTERNAL]: {
    title: "Connect External Service",
    description: "Tako sends its domain there and does not run it",
  },
}

const TYPE_ICON = {
  [SERVICE_TYPE.DOCKERFILE]: FileCodeIcon,
  [SERVICE_TYPE.IMAGE]: PackageIcon,
  [SERVICE_TYPE.COMPOSE]: CubeIcon,
  [SERVICE_TYPE.EXTERNAL]: GlobeIcon,
}

function initialForm(
  type: ServiceType,
  nodes: { id: string }[]
): CreateServiceForm {
  return {
    type,
    name: "",
    sourceMode: "github",
    selectedAccount: "",
    selectedRepo: "",
    gitBranch: "main",
    publicGitUrl: "",
    dockerImage: "",
    upstream: "",
    domain: "",
    targetNode: defaultTargetNode(nodes),
  }
}

interface CreateServiceContentProps {
  projectId: string
  initialType: ServiceType
  onClose: () => void
}

function CreateServiceContent({
  projectId,
  initialType,
  onClose,
}: CreateServiceContentProps) {
  const { nodes, refresh, syncedRepos } = usePlatformData()
  const accounts = React.useMemo(
    () => groupReposByAccount(syncedRepos),
    [syncedRepos]
  )
  const router = useRouter()
  const createServiceMutation = useCreateService()
  const { errors, validate, clearError, setErrors } = useZodForm(serviceSchema)

  const [draft, setForm] = React.useState(() => initialForm(initialType, nodes))
  const set = React.useCallback(
    (patch: Partial<CreateServiceForm>) =>
      setForm((current) => ({ ...current, ...patch })),
    []
  )
  // Nodes can arrive after the dialog opens; until one is picked, the first
  // node is the target.
  const form = draft.targetNode
    ? draft
    : { ...draft, targetNode: defaultTargetNode(nodes) }

  const [submitError, setSubmitError] = React.useState<string | null>(null)

  const formRef = React.useRef<HTMLFormElement>(null)
  const pendingFocus = React.useRef(false)
  const [focusTick, setFocusTick] = React.useState(0)

  // After a failed Create, scroll to the first field that complains.
  React.useEffect(() => {
    if (!pendingFocus.current) return
    pendingFocus.current = false
    const target = formRef.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"], [data-invalid="true"] :is(input, button, select, textarea), [role="alert"]'
    )
    const box = formRef.current
    if (box && target) {
      const offset =
        target.getBoundingClientRect().top - box.getBoundingClientRect().top
      box.scrollTo({
        top: box.scrollTop + offset - box.clientHeight / 3,
        behavior: "smooth",
      })
    }
    target?.focus({ preventScroll: true })
  }, [errors, focusTick])

  const failSubmit = () => {
    pendingFocus.current = true
    setFocusTick((tick) => tick + 1)
  }

  const handleTypeChange = (type: ServiceType) => {
    setForm((current) => ({
      ...current,
      type,
      ...(type === SERVICE_TYPE.IMAGE && current.name === current.selectedRepo
        ? { name: "" }
        : {}),
    }))
    setErrors({})
    setSubmitError(null)
  }

  const currentAccount = accounts.find(
    (a) => a.username === form.selectedAccount
  )

  const handleAccountChange = (account: string) => {
    clearError("selectedAccount")
    const next = accounts.find((a) => a.username === account)
    const first = next?.repos[0]
    set(
      first
        ? {
            selectedAccount: account,
            selectedRepo: first.name,
            gitBranch: first.defaultBranch,
            name: first.name,
          }
        : { selectedAccount: account }
    )
  }

  const handleRepoChange = (repoName: string) => {
    clearError("selectedRepo")
    const repo = currentAccount?.repos.find((r) => r.name === repoName)
    set(
      repo
        ? {
            selectedRepo: repoName,
            gitBranch: repo.defaultBranch,
            name: repo.name,
          }
        : { selectedRepo: repoName }
    )
  }

  const handlePublicUrlChange = (url: string) => {
    clearError("publicGitUrl")
    const repoName = url
      .replace(/\.git$/, "")
      .split("/")
      .filter(Boolean)
      .pop()
    set(
      repoName && (!form.name || form.name === "new-service")
        ? { publicGitUrl: url, name: repoName }
        : { publicGitUrl: url }
    )
  }

  const handleImageChange = (value: string) => {
    clearError("dockerImage")
    const cleanName = value
      .trim()
      .split("/")
      .pop()
      ?.split(":")[0]
      ?.replace(/[^a-zA-Z0-9-]/g, "-")
      .toLowerCase()
    set(
      cleanName && (!form.name || form.name === form.selectedRepo)
        ? { dockerImage: value, name: cleanName }
        : { dockerImage: value }
    )
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (createServiceMutation.isPending) return
    if (!validate(form)) {
      failSubmit()
      return
    }

    const isImage = form.type === SERVICE_TYPE.IMAGE
    const isExternal = form.type === SERVICE_TYPE.EXTERNAL
    const domain = normalizeHost(form.domain)
    const name = form.name.trim()
    setSubmitError(null)
    let created: ProjectService
    try {
      created = await createServiceMutation.mutateAsync({
        projectId,
        nodeId: form.targetNode,
        name,
        slug: slugify(name),
        type: form.type,
        repository:
          isImage || isExternal
            ? ""
            : form.sourceMode === "github"
              ? buildGitHubCloneUrl(form.selectedAccount, form.selectedRepo)
              : normalizeRepositoryUrl(form.publicGitUrl),
        branch: isImage || isExternal ? "" : form.gitBranch,
        image: isImage ? form.dockerImage.trim() : "",
        ...(isExternal && {
          upstream: form.upstream.trim(),
          domains: domain ? [domain] : [],
        }),
      })
    } catch (err) {
      setSubmitError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to create service."
      )
      return
    }

    // The detail page reads the service from the refreshed list.
    await refresh()
    onClose()
    router.push(`/projects/${projectId}/services/${created.id}`)
  }

  const copy = TYPE_COPY[form.type]
  const TypeIcon = TYPE_ICON[form.type]
  const section = { form, set, errors, clearError }

  return (
    <>
      <div className="border-b border-border px-6 py-4 pr-12">
        <DialogHeader className="gap-1 p-0">
          <DialogTitle className="flex items-center gap-2">
            <TypeIcon className="size-4 shrink-0 text-primary" />
            <span>{copy.title}</span>
          </DialogTitle>
          <DialogDescription className="text-xs text-muted-foreground">
            {copy.description}
          </DialogDescription>
        </DialogHeader>
      </div>

      <div className="border-b border-border px-6 py-3">
        <DeployTypeTabs type={form.type} onChange={handleTypeChange} />
      </div>

      <form
        ref={formRef}
        id="create-service-form"
        onSubmit={handleCreate}
        noValidate
        className="max-h-[min(66vh,calc(100dvh-16rem))] space-y-6 overflow-y-auto px-6 py-5"
      >
        {form.type === SERVICE_TYPE.EXTERNAL ? (
          <ExternalSection {...section} />
        ) : (
          <SourceSection
            {...section}
            accounts={accounts}
            onAccountChange={handleAccountChange}
            onRepoChange={handleRepoChange}
            onPublicUrlChange={handlePublicUrlChange}
            onImageChange={handleImageChange}
          />
        )}

        <ServiceSection {...section} nodes={nodes} />
      </form>

      {submitError && (
        <div
          role="alert"
          className="mx-6 mb-3 border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
        >
          {submitError}
        </div>
      )}

      <DialogFooter className="border-t border-border bg-card/40 px-6 py-3.5">
        <Button
          type="submit"
          form="create-service-form"

          disabled={createServiceMutation.isPending}
        >
          {createServiceMutation.isPending ? "Creating..." : "Create Service"}
        </Button>
      </DialogFooter>
    </>
  )
}

export function CreateServiceDialog({
  projectId,
  children,
  open,
  onOpenChange,
  initialType = SERVICE_TYPE.DOCKERFILE,
}: {
  projectId: string
  children?: React.ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
  initialType?: ServiceType
}) {
  const [internalOpen, setInternalOpen] = React.useState(false)
  const isControlled = open !== undefined
  const isOpen = isControlled ? open : internalOpen
  const setIsOpen = isControlled ? onOpenChange! : setInternalOpen

  return (
    <Dialog open={isOpen} onOpenChange={setIsOpen}>
      {children && <DialogTrigger render={children as React.ReactElement} />}
      <DialogContent className="gap-0 overflow-hidden p-0 sm:max-w-3xl md:max-w-4xl">
        {isOpen && (
          <CreateServiceContent
            key={`${projectId}-${initialType}`}
            projectId={projectId}
            initialType={initialType}
            onClose={() => setIsOpen(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
