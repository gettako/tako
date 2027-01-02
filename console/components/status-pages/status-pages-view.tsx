"use client"

import * as React from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import {
  BrowserIcon,
  EnvelopeSimpleIcon,
  MegaphoneIcon,
  PencilSimpleIcon,
  PlusIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { MailServerDialog } from "@/components/settings/mail-server-dialog"
import { RowActions } from "@/components/ui/actions-menu"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useDeleteStatusPage,
  useStatusPages,
  useTakoPro,
} from "@/hooks/use-tako-pro"
import { useMailServer } from "@/hooks/use-mail-server"
import { confirmAction } from "@/lib/confirm"
import { isAdminRole } from "@/lib/roles"
import { canOpenFeature, hasFeature, mainBrand, pageName } from "@/lib/tako-pro"
import type { StatusPage } from "@/services/tako-pro.service"

const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`

/** The public pages of Tako Pro. The menu leads here only for an admin with a license. */
export function StatusPagesView() {
  const router = useRouter()
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const pro = useTakoPro()
  const status = pro.data?.installed ? pro.data.status : undefined
  const main = mainBrand(status)
  const canOpen = isAdmin && canOpenFeature(status, "status-pages")
  const query = useStatusPages(canOpen)
  const remove = useDeleteStatusPage()
  const [isMailOpen, setMailOpen] = React.useState(false)
  const mail = useMailServer(isAdmin).data
  const { data } = query
  const canEdit = hasFeature(status, "status-pages") && Boolean(data)

  if (pro.data && !canOpen) {
    return (
      <div className="space-y-6">
        <PageHeader title="Status Pages" />
        <EmptyState
          icon={BrowserIcon}
          title="No access to status pages"
          description="They need a Tako Pro license, and only an admin can open them."
        />
      </div>
    )
  }

  const handleDelete = async (page: StatusPage) => {
    const confirmed = await confirmAction({
      title: `Delete the status page of ${pageName(page, main)}?`,
      description: page.subscribers
        ? `${count(page.subscribers, "subscriber")} will be deleted too. This cannot be undone.`
        : "This cannot be undone.",
      label: "Delete Page",
      destructive: true,
    })
    if (confirmed) remove.mutate(page.id)
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Status Pages"
        description="Show your clients whether their site is up, on your own domain."
        primary={{
          label: "Add Page",
          icon: PlusIcon,
          disabled: !canEdit,
          onClick: () => router.push("/status-pages/new"),
        }}
        secondary={[
          {
            label: "Mail Server",
            icon: EnvelopeSimpleIcon,
            disabled: !mail,
            onClick: () => setMailOpen(true),
          },
        ]}
      />

      {status && !status.pro && (
        <p className="border border-border bg-card p-4 text-sm text-foreground">
          The pages are offline, because Tako Pro has ended. They come back with
          a new license in the{" "}
          <Link
            href="/settings#tako-pro"
            className="underline underline-offset-4"
          >
            settings
          </Link>
          .
        </p>
      )}
      {data?.mailError && (
        <p
          role="alert"
          className="border border-destructive/30 bg-destructive/10 p-3 text-xs wrap-anywhere text-destructive"
        >
          {data.mailError}
        </p>
      )}
      {remove.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {remove.error.message}
        </p>
      )}

      {!data ? (
        pro.error || query.error ? (
          <LoadError what="the status pages" query={pro.error ? pro : query} />
        ) : (
          <div className="flex h-64 items-center justify-center border border-border bg-card text-xs text-muted-foreground">
            Loading status pages...
          </div>
        )
      ) : data.pages.length === 0 ? (
        <EmptyState
          icon={BrowserIcon}
          title="No status pages yet"
          description="Add one for each client who should not see the services of the others."
        />
      ) : (
        <div className="divide-y divide-border border border-border bg-card">
          {data.pages.map((page) => (
            <div
              key={page.id}
              className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 p-5"
            >
              <div className="min-w-0 flex-1 basis-52 space-y-1">
                <h2 className="text-sm font-medium wrap-anywhere text-foreground">
                  {pageName(page, main)}
                </h2>
                <p className="text-xs wrap-anywhere text-muted-foreground">
                  <a
                    href={`https://${page.domain}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-foreground underline underline-offset-4"
                  >
                    {page.domain}
                  </a>
                  , {count(page.services.length, "service")},{" "}
                  {count(page.subscribers, "subscriber")}
                  {page.hasPassword && ", with a password"}
                </p>
              </div>
              <div className="flex items-center sm:gap-1.5">
                <RowActions
                  name={pageName(page, main)}
                  actions={[
                    ...(page.announcements &&
                    canOpenFeature(status, "announcements")
                      ? [
                          {
                            label: "Announcements",
                            icon: MegaphoneIcon,
                            disabled: !canEdit,
                            onClick: () =>
                              router.push(
                                `/status-pages/${page.id}/announcements`
                              ),
                          },
                        ]
                      : []),
                    {
                      label: "Edit",
                      icon: PencilSimpleIcon,
                      disabled: !canEdit,
                      onClick: () => router.push(`/status-pages/${page.id}`),
                    },
                    {
                      label: "Delete",
                      icon: TrashIcon,
                      destructive: true,
                      disabled: remove.isPending,
                      onClick: () => void handleDelete(page),
                    },
                  ]}
                />
              </div>
            </div>
          ))}
        </div>
      )}
      {data && data.pages.length > 0 && mail && !mail.host && (
        <p className="text-xs text-muted-foreground">
          Visitors can subscribe to emails once a mail server is set.
        </p>
      )}

      {isMailOpen && mail && (
        <MailServerDialog mail={mail} onClose={() => setMailOpen(false)} />
      )}
    </div>
  )
}
