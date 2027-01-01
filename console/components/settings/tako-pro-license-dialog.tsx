"use client"

import * as React from "react"
import {
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
  KeyIcon,
  ListChecksIcon,
} from "@phosphor-icons/react"

import { Field, FieldLabel } from "@/components/ui/field"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import type {
  useActivateTakoPro,
  usePasteLicenseList,
} from "@/hooks/use-tako-pro"
import { copyToClipboard } from "@/lib/clipboard"
import type { TakoPro } from "@/services/tako-pro.service"

export function Working({ children }: { children: React.ReactNode }) {
  return (
    <output className="flex items-center gap-2 text-sm text-foreground">
      <CircleNotchIcon
        aria-hidden="true"
        className="size-3.5 animate-spin text-muted-foreground"
      />
      {children}
    </output>
  )
}

export function InstallationId({ label, id }: { label: string; id: string }) {
  const [copied, setCopied] = React.useState(false)

  const handleCopy = async () => {
    if (!(await copyToClipboard(id))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <div className="space-y-1 text-sm">
      <h3 className="text-xs font-medium text-foreground">{label}</h3>
      <div className="flex items-center justify-between gap-2">
        <code className="font-mono text-[13px] wrap-anywhere text-foreground">
          {id}
        </code>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="max-sm:min-h-11"
          onClick={() => void handleCopy()}
        >
          {copied ? <CheckIcon /> : <CopyIcon />}
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
    </div>
  )
}

/** Activating goes on when the dialog is closed. */
export function TakoProLicenseDialog({
  pro,
  activate,
  working,
  replace,
  onClose,
}: {
  pro: TakoPro
  activate: ReturnType<typeof useActivateTakoPro>
  working: string
  replace: boolean
  onClose: () => void
}) {
  const [text, setText] = React.useState("")
  const id = React.useId()
  const canActivate = pro.available || pro.installed

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            activate.mutate(text.trim(), { onSuccess: onClose })
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <KeyIcon className="size-4 shrink-0" />
              {replace ? "Replace the license" : "Activate a license"}
            </DialogTitle>
            <DialogDescription>
              {!canActivate
                ? "This version of Tako cannot activate a license yet, because Tako Pro has no public download."
                : pro.installed
                  ? "It is checked on this server."
                  : "Activating downloads one container, which runs beside the Tako master and checks the license there. Once a day it reports the nodes in use to gettako.dev, until you turn that off."}
            </DialogDescription>
          </DialogHeader>

          <InstallationId
            label="Works only with this installation ID"
            id={pro.installationId}
          />

          <Field>
            <FieldLabel htmlFor={id} className="text-xs">
              Paste your license
            </FieldLabel>
            <Textarea
              id={id}
              value={text}
              onChange={(e) => setText(e.target.value)}
              placeholder="fugu1."
              rows={4}
              spellCheck={false}
              autoCapitalize="none"
              autoComplete="off"
              disabled={activate.isPending}
              aria-invalid={activate.error ? true : undefined}
              aria-describedby={activate.error ? `${id}-error` : undefined}
              className="max-h-48 font-mono text-xs break-all"
            />
            {activate.error && (
              <p
                id={`${id}-error`}
                role="alert"
                className="text-xs wrap-anywhere text-destructive"
              >
                {activate.error.message}
              </p>
            )}
            {working && <Working>{working}</Working>}
          </Field>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"

              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Close
            </Button>
            <Button
              type="submit"

              className="max-sm:min-h-11"
              disabled={!canActivate || !text.trim() || activate.isPending}
            >
              {replace ? "Replace License" : "Activate"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function LicenseListDialog({
  list,
  onClose,
}: {
  list: ReturnType<typeof usePasteLicenseList>
  onClose: () => void
}) {
  const [text, setText] = React.useState("")
  const id = React.useId()

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            list.mutate(text, { onSuccess: onClose })
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ListChecksIcon className="size-4 shrink-0" />
              Paste a list of revoked licenses
            </DialogTitle>
            <DialogDescription>
              For a server without internet.
            </DialogDescription>
          </DialogHeader>
          <Field>
            <FieldLabel htmlFor={id} className="text-xs">
              Content of license.json
            </FieldLabel>
            <Textarea
              id={id}
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={4}
              spellCheck={false}
              autoComplete="off"
              aria-invalid={list.error ? true : undefined}
              aria-describedby={list.error ? `${id}-error` : undefined}
              className="max-h-48 font-mono text-xs break-all"
            />
            {list.error && (
              <p
                id={`${id}-error`}
                role="alert"
                className="text-xs wrap-anywhere text-destructive"
              >
                {list.error.message}
              </p>
            )}
          </Field>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"

              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Close
            </Button>
            <Button
              type="submit"

              className="max-sm:min-h-11"
              disabled={!text.trim() || list.isPending}
            >
              Save List
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
