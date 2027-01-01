"use client"

import * as React from "react"
import { EnvelopeSimpleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useSaveMailServer, useTestMailServer } from "@/hooks/use-mail-server"
import { confirmAction } from "@/lib/confirm"
import type { ShownMailServer } from "@/services/settings.service"

const BUTTON = "max-sm:min-h-11"

/** The one mail server of Tako, for alerts, invites and status pages. */
export function MailServerDialog({
  mail,
  onClose,
}: {
  mail: ShownMailServer
  onClose: () => void
}) {
  const { currentUser } = usePlatformData()
  const save = useSaveMailServer()
  const test = useTestMailServer()
  const [host, setHost] = React.useState(mail.host)
  const [port, setPort] = React.useState(String(mail.port || 587))
  const [user, setUser] = React.useState(mail.user)
  const [password, setPassword] = React.useState("")
  const [from, setFrom] = React.useState(mail.from)
  const id = React.useId()
  const error = save.error ?? test.error

  const handleTurnOff = async () => {
    const confirmed = await confirmAction({
      title: "Turn email off?",
      description:
        "Alerts, invites and status pages send no email until you set a mail server again.",
      label: "Turn Off",
      destructive: true,
    })
    if (!confirmed) return
    save.mutate(
      { host: "", port: 0, user: "", password: "", from: "" },
      { onSuccess: onClose }
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            test.reset()
            save.mutate(
              {
                host: host.trim(),
                port: Number(port),
                user: user.trim(),
                password,
                from: from.trim(),
              },
              {
                // A server that was never tried is worth little.
                onSuccess: () => test.mutate(currentUser.email),
              }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <EnvelopeSimpleIcon className="size-4 shrink-0" />
              Mail Server
            </DialogTitle>
            <DialogDescription>
              Saving sends a test to {currentUser.email}.
            </DialogDescription>
          </DialogHeader>

          <div className="grid grid-cols-[1fr_6rem] gap-3">
            <Field>
              <FieldLabel htmlFor={`${id}-host`} className="text-xs">
                Server
              </FieldLabel>
              <Input
                id={`${id}-host`}
                value={host}
                placeholder="smtp.example.com"
                autoCapitalize="none"
                spellCheck={false}
                required
                onChange={(e) => setHost(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-port`} className="text-xs">
                Port
              </FieldLabel>
              <Input
                id={`${id}-port`}
                type="number"
                min={1}
                max={65535}
                value={port}
                required
                onChange={(e) => setPort(e.target.value)}
              />
            </Field>
          </div>
          <Field>
            <FieldLabel htmlFor={`${id}-user`} className="text-xs">
              User
            </FieldLabel>
            <Input
              id={`${id}-user`}
              value={user}
              autoCapitalize="none"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setUser(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-password`} className="text-xs">
              Password
            </FieldLabel>
            <Input
              id={`${id}-password`}
              type="password"
              value={password}
              autoComplete="new-password"
              placeholder={mail.hasPassword ? "Unchanged" : undefined}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-from`} className="text-xs">
              Sender
            </FieldLabel>
            <Input
              id={`${id}-from`}
              type="email"
              value={from}
              placeholder="tako@example.com"
              required
              onChange={(e) => setFrom(e.target.value)}
            />
          </Field>

          {error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {error.message}
              {test.error && " The settings are saved."}
            </p>
          )}
          {test.isSuccess && (
            <output className="text-sm text-foreground">
              Saved. The test is on its way to {currentUser.email}.
            </output>
          )}
          <DialogFooter>
            {mail.host && (
              <Button
                type="button"
                variant="outline"
                className={`${BUTTON} text-destructive hover:text-destructive sm:mr-auto`}
                onClick={() => void handleTurnOff()}
              >
                Turn Off
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              className={BUTTON}
              onClick={onClose}
            >
              Close
            </Button>
            <Button
              type="submit"
              className={BUTTON}
              disabled={save.isPending || test.isPending}
            >
              {save.isPending || test.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
