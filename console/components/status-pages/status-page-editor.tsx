"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import {
  BrowserIcon,
  FloppyDiskIcon,
  UploadSimpleIcon,
  XIcon,
} from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { ServiceLayout } from "@/components/status-pages/service-layout"
import { StatusPagePreview } from "@/components/status-pages/status-page-preview"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useHasStatusPages,
  useSaveStatusPage,
  useStatusPages,
} from "@/hooks/use-tako-pro"
import { confirmAction } from "@/lib/confirm"
import { fromLayout, toLayout } from "@/lib/status-page-layout"
import {
  statusPageLogoUrl,
  type StatusPage,
  type StatusPageLabel,
} from "@/services/tako-pro.service"
import { NODE_ROLE } from "@/types/platform"

const LIST = "/status-pages"
const MAX_LOGO_BYTES = 256 * 1024
const NO_LABEL: StatusPageLabel = { name: "", about: "" }

/** Adds or changes a status page. */
export function StatusPageEditor({ pageId }: { pageId: string }) {
  const router = useRouter()
  const query = useStatusPages(useHasStatusPages())
  const isNew = pageId === "new"
  const page = query.data?.pages.find(({ id }) => id === pageId)

  if (query.data && (isNew || page)) {
    return <Editor page={page} hasLabels={query.data.hasLabels ?? false} />
  }
  return (
    <div className="space-y-6">
      <PageHeader title={isNew ? "Add a status page" : "Edit a status page"} />
      {query.error ? (
        <LoadError what="the status page" query={query} />
      ) : query.data ? (
        <EmptyState
          icon={BrowserIcon}
          title="Status page not found"
          description="It may have been deleted."
          actionLabel="Back to Status Pages"
          onAction={() => router.push(LIST)}
        />
      ) : (
        <div className="flex h-64 items-center justify-center border border-border bg-card text-xs text-muted-foreground">
          Loading the status page...
        </div>
      )}
    </div>
  )
}

const readBase64 = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(",")[1] ?? "")
    reader.onerror = () => reject(new Error("The logo could not be read"))
    reader.readAsDataURL(file)
  })

function Editor({
  page,
  hasLabels,
}: {
  page?: StatusPage
  hasLabels: boolean
}) {
  const router = useRouter()
  const { services, projects, nodes } = usePlatformData()
  const save = useSaveStatusPage()
  const [name, setName] = React.useState(page?.name ?? "")
  const [domain, setDomain] = React.useState(page?.domain ?? "")
  const [stored, setLayout] = React.useState(() =>
    toLayout(page ?? { services: [] })
  )
  const [labels, setLabels] = React.useState(page?.labels ?? {})
  // Undefined keeps the stored logo, and empty removes it.
  const [logo, setLogo] = React.useState<string>()
  const [logoError, setLogoError] = React.useState("")
  const [isDirty, setDirty] = React.useState(false)
  const [problem, setProblem] = React.useState("")
  const fileRef = React.useRef<HTMLInputElement>(null)
  const id = React.useId()
  const master = nodes.find((node) => node.role === NODE_ROLE.MASTER)
  const ip = master?.publicIp || master?.ipAddress
  const choices = services
    .filter((service) => !service.databaseType)
    .map((service) => ({
      id: service.id,
      name: service.name,
      project: projects.find((it) => it.id === service.projectId)?.name ?? "",
    }))
    .sort((a, b) => a.name.localeCompare(b.name))
  // A service that was deleted leaves the page by itself.
  const layout = stored.filter(
    (it) => it.kind === "group" || choices.some((choice) => choice.id === it.id)
  )
  const labelOf = (service: string): StatusPageLabel => {
    const label = labels[service] ?? NO_LABEL
    return {
      name:
        label.name.trim() ||
        (choices.find((choice) => choice.id === service)?.name ?? ""),
      about: label.about.trim(),
    }
  }
  const logoSrc = logo
    ? `data:;base64,${logo}`
    : logo === undefined && page?.hasLogo
      ? statusPageLogoUrl(page.id)
      : ""

  React.useEffect(() => {
    if (!isDirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [isDirty])

  /** Every change goes through here, so that none is lost without a question. */
  const change =
    <T,>(set: (value: T) => void) =>
    (value: T) => {
      set(value)
      setDirty(true)
      setProblem("")
    }

  const upload = async (file?: File) => {
    if (fileRef.current) fileRef.current.value = ""
    if (!file) return
    if (file.size > MAX_LOGO_BYTES) {
      setLogoError("The logo must be at most 256 KB")
      return
    }
    try {
      change(setLogo)(await readBase64(file))
      setLogoError("")
    } catch (error) {
      setLogoError((error as Error).message)
    }
  }

  const handleCancel = async () => {
    const leave =
      !isDirty ||
      (await confirmAction({
        title: "Discard your changes?",
        description: "They are not saved yet.",
        label: "Discard Changes",
        destructive: true,
      }))
    if (leave) router.push(LIST)
  }

  const handleSave = () => {
    const { services, groups } = fromLayout(layout)
    const empty = groups.find((group) => group.services.length === 0)
    const why = !name.trim()
      ? "The page needs a name."
      : !domain.trim()
        ? "The page needs a domain."
        : services.length === 0
          ? "Choose at least one service."
          : groups.some((group) => !group.name)
            ? "Every group needs a name."
            : empty
              ? `Move a service to the group ${empty.name}, or delete the group.`
              : ""
    setProblem(why)
    if (why) return
    save.mutate(
      {
        id: page?.id ?? "",
        name: name.trim(),
        domain: domain.trim().toLowerCase(),
        services,
        groups,
        ...(hasLabels && { labels }),
        ...(logo !== undefined && { logo }),
      },
      {
        onSuccess: () => {
          setDirty(false)
          router.push(LIST)
        },
      }
    )
  }

  const error = problem || save.error?.message
  return (
    <div className="space-y-6">
      <PageHeader
        title={page ? page.name : "Add a status page"}
        primary={{
          label: save.isPending ? "Saving..." : page ? "Save Page" : "Add Page",
          icon: FloppyDiskIcon,
          disabled: save.isPending,
          onClick: handleSave,
        }}
        secondary={[
          {
            label: "Cancel",
            icon: XIcon,
            onClick: () => void handleCancel(),
          },
        ]}
      />
      {error && (
        <p
          role="alert"
          className="border border-destructive/30 bg-destructive/10 p-3 text-xs wrap-anywhere text-destructive"
        >
          {error}
        </p>
      )}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <div className="min-w-0 space-y-6">
          <section
            aria-label="Page"
            className="grid gap-5 border border-border bg-card p-5 sm:grid-cols-2"
          >
            <Field>
              <FieldLabel htmlFor={`${id}-name`} className="text-xs">
                Name
              </FieldLabel>
              <Input
                id={`${id}-name`}
                value={name}
                maxLength={80}
                onChange={(e) => change(setName)(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-domain`} className="text-xs">
                Domain
              </FieldLabel>
              <Input
                id={`${id}-domain`}
                value={domain}
                placeholder="status.example.com"
                autoCapitalize="none"
                spellCheck={false}
                aria-describedby={ip ? `${id}-dns` : undefined}
                onChange={(e) => change(setDomain)(e.target.value)}
              />
              {ip && (
                <p id={`${id}-dns`} className="text-xs text-muted-foreground">
                  Point an A record for it to {ip}
                </p>
              )}
            </Field>
            <div className="space-y-2 sm:col-span-2">
              <h2 className="text-xs font-medium text-foreground">Logo</h2>
              <div className="flex flex-wrap items-center gap-2">
                {logoSrc && (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={logoSrc}
                    alt="The chosen logo"
                    className="mr-2 h-8 max-w-32 object-contain"
                  />
                )}
                <input
                  ref={fileRef}
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  className="hidden"
                  aria-label="Choose a logo"
                  onChange={(e) => void upload(e.target.files?.[0])}
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => fileRef.current?.click()}
                >
                  <UploadSimpleIcon />
                  Upload Logo
                </Button>
                {logoSrc && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => change(setLogo)("")}
                  >
                    Remove Logo
                  </Button>
                )}
              </div>
              {logoError && (
                <p role="alert" className="text-xs text-destructive">
                  {logoError}
                </p>
              )}
            </div>
          </section>
          <ServiceLayout
            choices={choices}
            layout={layout}
            onLayout={change(setLayout)}
            labels={hasLabels ? labels : undefined}
            onLabel={(service, label) =>
              change(setLabels)({ ...labels, [service]: label })
            }
            labelOf={labelOf}
          />
        </div>
        <StatusPagePreview
          name={name}
          logo={logoSrc}
          layout={layout}
          labelOf={labelOf}
        />
      </div>
    </div>
  )
}
