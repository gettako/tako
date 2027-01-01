"use client"

import * as React from "react"

import { MailServerDialog } from "@/components/settings/mail-server-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { useMailServer } from "@/hooks/use-mail-server"

/** Only an admin can read the mail server. */
export function MailServerSection() {
  const query = useMailServer(true)
  const [isOpen, setOpen] = React.useState(false)
  const mail = query.data

  return (
    <section className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Mail server"
        description="Used for alerts, invites, client reports and status page subscribers."
        action={
          mail && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:min-h-11"
              onClick={() => setOpen(true)}
            >
              {mail.host ? "Change" : "Set Up"}
            </Button>
          )
        }
      />
      {mail ? (
        <p className="text-sm wrap-anywhere text-foreground">
          {mail.host
            ? `${mail.host}, from ${mail.from}`
            : "No emails are sent until you set a mail server."}
        </p>
      ) : query.error ? (
        <LoadError what="the mail server" query={query} />
      ) : (
        <p className="text-xs text-muted-foreground">Loading...</p>
      )}
      {isOpen && mail && (
        <MailServerDialog mail={mail} onClose={() => setOpen(false)} />
      )}
    </section>
  )
}
