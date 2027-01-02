"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import { BrowserIcon, FloppyDiskIcon, XIcon } from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { LogoField, logoSource } from "@/components/status-pages/logo-field"
import { ServiceLayout } from "@/components/status-pages/service-layout"
import { PagePassword } from "@/components/status-pages/page-password"
import { StatusPagePreview } from "@/components/status-pages/status-page-preview"
import { EmptyState } from "@/components/ui/empty-state"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useHasStatusPages,
  useMainBrand,
  useSaveStatusPage,
  useStatusPages,
  useTakoPro,
} from "@/hooks/use-tako-pro"
import { confirmAction } from "@/lib/confirm"
import { fromLayout, toLayout } from "@/lib/status-page-layout"
import { hasFeature, pageLogo, pageName } from "@/lib/tako-pro"
import type { StatusPage, StatusPageLabel } from "@/services/tako-pro.service"
import { NODE_ROLE } from "@/types/platform"

const LIST = "/status-pages"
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
      <PageHeader title={isNew ? "Add a Status Page" : "Edit a Status Page"} />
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
  const main = useMainBrand()
  const canLock = hasFeature(useTakoPro().data?.status, "page-password")
  const [name, setName] = React.useState(page?.name ?? "")
  const [domain, setDomain] = React.useState(page?.domain ?? "")
  const [stored, setLayout] = React.useState(() =>
    toLayout(page ?? { services: [] })
  )
  const [labels, setLabels] = React.useState(page?.labels ?? {})
  // Undefined keeps the stored logo, and empty removes it.
  const [logo, setLogo] = React.useState<string>()
  // Undefined keeps the stored password, and empty removes it.
  const [password, setPassword] = React.useState<string>()
  const [isDirty, setDirty] = React.useState(false)
  const [problem, setProblem] = React.useState("")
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
  const usesMain = Boolean(main.name) && !name.trim()
  const logoSrc = logoSource(logo, page ? pageLogo(page) : "")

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
    const why =
      !name.trim() && !main.name
        ? "The page needs a name."
        : !domain.trim()
          ? "The page needs a domain."
          : services.length === 0
            ? "Choose at least one service."
            : groups.some((group) => !group.name)
              ? "Every group needs a name."
              : empty
                ? `Move a service to the group ${empty.name}, or delete the group.`
                : password && password.length < 8
                  ? "The password needs at least 8 characters."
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
        ...(canLock && password !== undefined && { password }),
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
        title={page ? pageName(page, main) : "Add a Status Page"}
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
                placeholder={main.name}
                aria-describedby={usesMain ? `${id}-main` : undefined}
                onChange={(e) => change(setName)(e.target.value)}
              />
              {usesMain && (
                <p id={`${id}-main`} className="text-xs text-muted-foreground">
                  From the main brand
                </p>
              )}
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
            <div className="sm:col-span-2">
              <LogoField
                src={logoSrc}
                fallback={main.logo}
                onChange={change(setLogo)}
              />
            </div>
            {canLock && (
              <PagePassword
                value={password}
                isStored={page?.hasPassword ?? false}
                subscribers={page?.subscribers ?? 0}
                onChange={change(setPassword)}
              />
            )}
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
          main={main}
          layout={layout}
          labelOf={labelOf}
        />
      </div>
    </div>
  )
}
