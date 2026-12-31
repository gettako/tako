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
  usePasteLicenceList,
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

/** Activating goes on when the dialog is closed. */
export function TakoProLicenceDialog({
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
  const [copied, setCopied] = React.useState(false)
  const id = React.useId()
  const canActivate = pro.available || pro.installed

  const handleCopy = async () => {
    if (!(await copyToClipboard(pro.installationId))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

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
              {replace ? "Replace the licence" : "Activate a licence"}
            </DialogTitle>
            <DialogDescription>
              {!canActivate
                ? "This version of Tako cannot activate a licence yet, because Tako Pro has no public download."
                : pro.installed
                  ? "It is checked on this server."
                  : "Activating downloads one container, which runs beside the Tako master and checks the licence there. Once a day it reports the nodes in use to gettako.dev, until you turn that off."}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-1 text-sm">
            <h3 className="text-muted-foreground">
              Works only with this installation ID
            </h3>
            <div className="flex items-center justify-between gap-2">
              <code className="font-mono text-[13px] wrap-anywhere text-foreground">
                {pro.installationId}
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

          <Field>
            <FieldLabel htmlFor={id} className="text-xs">
              Paste your licence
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
              {replace ? "Replace Licence" : "Activate"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function LicenceListDialog({
  list,
  onClose,
}: {
  list: ReturnType<typeof usePasteLicenceList>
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
              Paste a list of revoked licences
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
