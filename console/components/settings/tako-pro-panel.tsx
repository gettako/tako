"use client"

import * as React from "react"
import { CheckIcon, CircleNotchIcon, CopyIcon } from "@phosphor-icons/react"

import { UninstallDialog } from "@/components/nodes/uninstall-fugu-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { TakoProTrialDialog } from "@/components/settings/tako-pro-trial-dialog"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { LoadError } from "@/components/ui/load-error"
import { Textarea } from "@/components/ui/textarea"
import {
  useActivateFuguPro,
  useFuguPro,
  useRemoveFuguPro,
  useSaveFuguProSettings,
  useUpdateFuguLicenceList,
} from "@/hooks/use-fugu-pro"
import { usePlatformData } from "@/context/platform-data-context"
import { formatRelativeTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { describeLicence, describeNodes } from "@/lib/fugu-pro"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { FuguPro, FuguProStatus } from "@/services/fugu-pro.service"

const FEATURES = [
  "A weekly and monthly PDF report for each project, with your own name on it",
  "Rules that stop honest visitors by mistake, found for you",
  "A message when attacks peak",
  "Statistics for 13 months, without visitor addresses",
  "One skipped rule for many services at once",
]

export function TakoProPanel() {
  const query = useFuguPro()
  const activate = useActivateFuguPro()
  const remove = useRemoveFuguPro()
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const [uninstalling, setUninstalling] = React.useState(false)
  const [asking, setAsking] = React.useState(false)
  const pro = query.data

  if (!pro) {
    return query.error ? (
      <LoadError what="Tako Pro" query={query} />
    ) : (
      <p className="text-xs text-muted-foreground">Loading...</p>
    )
  }

  const { status } = pro
  const starting = pro.installed && !status && !pro.error
  const error = remove.error?.message ?? (activate.isPending ? "" : pro.error)

  return (
    <div className="space-y-6">
      <section className="space-y-4 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          title="Tako Pro"
          description="Unlocks features that save work on the nodes your licence covers, without changing Tako's free features or Fugu's basic protection."
          action={
            isAdmin &&
            pro.installed && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="text-destructive hover:text-destructive max-sm:min-h-11 max-sm:w-full"
                disabled={activate.isPending || remove.isPending}
                onClick={() => setUninstalling(true)}
              >
                {remove.isPending ? "Uninstalling..." : "Uninstall Tako Pro"}
              </Button>
            )
          }
        />

        {!status?.pro && (
          <ul className="space-y-2 text-sm text-foreground">
            {FEATURES.map((text) => (
              <li key={text} className="flex items-start gap-2">
                <CheckIcon
                  aria-hidden="true"
                  className="mt-0.5 size-4 shrink-0 text-primary"
                />
                {text}
              </li>
            ))}
          </ul>
        )}

        {!status?.pro && (
          <p className="text-sm text-muted-foreground">
            For now all of them are for Fugu. Without Fugu, Pro mainly supports
            the project. Business adds support by a person, for Tako and Fugu.
          </p>
        )}

        <p className="text-sm text-muted-foreground">
          The licence covers Tako and Fugu only. It does not cover CrowdSec, its
          blocklists, its Premium services or official CrowdSec support.
        </p>

        {!pro.available && !pro.installed && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-3 text-sm text-foreground">
            {isAdmin ? (
              <Button
                type="button"
                size="sm"
                className="max-sm:min-h-11 max-sm:w-full"
                onClick={() => setAsking(true)}
              >
                Get a licence
              </Button>
            ) : (
              <span>Tako Pro cannot be bought yet.</span>
            )}
            <a
              href="https://docs.gettako.dev/tako-pro"
              target="_blank"
              rel="noopener noreferrer"
              className="underline underline-offset-4"
            >
              See what is planned
            </a>
          </div>
        )}

        {error && (
          <p role="alert" className="text-xs wrap-anywhere text-destructive">
            {error}
          </p>
        )}
      </section>

      {isAdmin && <Licence pro={pro} activate={activate} starting={starting} />}
      {isAdmin && status?.licenseId && (
        <Settings
          // Fresh fields when someone else saved other settings.
          key={JSON.stringify([
            status.reportName,
            status.weeklyOff,
            status.listOff,
          ])}
          status={status}
        />
      )}

      {asking && (
        <TakoProTrialDialog
          installationId={pro.installationId}
          onClose={() => setAsking(false)}
        />
      )}

      {uninstalling && (
        <UninstallDialog
          title="Uninstall Tako Pro?"
          description="Reports, the review and alerts end. Fugu keeps protecting your services."
          keep="The reports and the statistics stay. They are back when you activate a licence again."
          purge="Also deletes the licence, the reports, the statistics and the image. This cannot be undone."
          onConfirm={(choice) => remove.mutate(choice === "purge")}
          onClose={() => setUninstalling(false)}
        />
      )}
    </div>
  )
}

function Licence({
  pro,
  activate,
  starting,
}: {
  pro: FuguPro
  activate: ReturnType<typeof useActivateFuguPro>
  starting: boolean
}) {
  const [text, setText] = React.useState("")
  const [copied, setCopied] = React.useState(false)
  const id = React.useId()
  const { status } = pro
  const now = status && describeLicence(status)
  const licensed = status?.phase === "active" || status?.phase === "grace"
  const canActivate = pro.available || pro.installed

  const handleCopy = async () => {
    if (!(await copyToClipboard(pro.installationId))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <section className="space-y-5 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader title="Licence" />

      {now && (
        <div className="space-y-1 text-sm">
          <p
            className={cn(
              "wrap-anywhere",
              now.warn ? "text-destructive" : "text-foreground"
            )}
          >
            {now.text}
          </p>
          {licensed && (
            <p className="text-muted-foreground">{describeNodes(status)}</p>
          )}
        </div>
      )}

      <div className="space-y-2">
        <h3 className="text-sm font-medium text-foreground">Installation ID</h3>
        <div className="flex flex-wrap items-center gap-2">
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
        <p className="text-xs text-muted-foreground">
          Send this ID with your order. The licence works only on this
          installation.
        </p>
      </div>

      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          activate.mutate(text.trim(), { onSuccess: () => setText("") })
        }}
      >
        <Label htmlFor={id}>
          {licensed ? "Paste a new licence" : "Paste your licence"}
        </Label>
        <Textarea
          id={id}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="fugu1."
          rows={3}
          spellCheck={false}
          autoCapitalize="none"
          autoComplete="off"
          disabled={activate.isPending}
          aria-invalid={activate.error ? true : undefined}
          aria-describedby={activate.error ? `${id}-error` : `${id}-hint`}
          className="font-mono text-xs break-all"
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
        {!pro.installed && !activate.isPending && (
          <p id={`${id}-hint`} className="text-xs text-muted-foreground">
            {canActivate
              ? "Activating downloads one container, which runs beside the Tako master and checks the licence there."
              : "This version of Tako cannot activate a licence yet, because Tako Pro has no public download."}
          </p>
        )}
        {(activate.isPending || starting) && (
          <output className="flex items-center gap-2 text-sm text-foreground">
            <CircleNotchIcon
              aria-hidden="true"
              className="size-3.5 animate-spin text-muted-foreground"
            />
            {status ? "Checking the licence..." : "Installing Tako Pro..."}
          </output>
        )}
        <Button
          type="submit"
          size="sm"
          className="max-sm:min-h-11 max-sm:w-full"
          disabled={!canActivate || !text.trim() || activate.isPending}
        >
          {licensed ? "Replace licence" : "Activate"}
        </Button>
      </form>
    </section>
  )
}

function Settings({ status }: { status: FuguProStatus }) {
  const save = useSaveFuguProSettings()
  const list = useUpdateFuguLicenceList()
  const [name, setName] = React.useState(status.reportName)
  const [weekly, setWeekly] = React.useState(!status.weeklyOff)
  const [look, setLook] = React.useState(!status.listOff)
  const [pasting, setPasting] = React.useState(false)
  const [pasted, setPasted] = React.useState("")
  const id = React.useId()
  const changed =
    name.trim() !== status.reportName ||
    weekly === status.weeklyOff ||
    look === status.listOff
  const listError = list.error?.message ?? status.listError

  return (
    <section className="space-y-5 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader title="Settings" />

      <form
        className="space-y-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({
            reportName: name.trim(),
            weeklyOff: !weekly,
            listOff: !look,
          })
        }}
      >
        <div className="max-w-sm space-y-2">
          <Label htmlFor={`${id}-name`}>Your name on reports</Label>
          <Input
            id={`${id}-name`}
            value={name}
            maxLength={80}
            onChange={(e) => setName(e.target.value)}
          />
        </div>

        <div className="space-y-1">
          <Choice checked={weekly} onChange={setWeekly}>
            Send a summary every Monday to the notification channels
          </Choice>
          <Choice
            checked={look}
            onChange={setLook}
            hint="Loads a public list from gettako.dev. The request carries no licence and no ID."
          >
            Check once a week for revoked licences
          </Choice>
        </div>

        {save.error && (
          <p role="alert" className="text-xs text-destructive">
            {save.error.message}
          </p>
        )}
        <Button
          type="submit"
          size="sm"
          className="max-sm:min-h-11 max-sm:w-full"
          disabled={!changed || save.isPending}
        >
          {save.isPending ? "Saving..." : "Save"}
        </Button>
      </form>

      <div className="space-y-3 border-t border-border pt-5">
        <h3 className="text-sm font-medium text-foreground">Licence list</h3>
        <p className="text-xs text-muted-foreground">
          {status.listCheckedAt
            ? `Last checked ${formatRelativeTime(status.listCheckedAt).toLowerCase()}`
            : "Not checked yet"}
        </p>
        {listError && !list.isPending && (
          <p role="alert" className="text-xs wrap-anywhere text-destructive">
            {listError} Tako Pro keeps working.
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:min-h-11"
            disabled={list.isPending}
            onClick={() => list.mutate("")}
          >
            {list.isPending ? "Checking..." : "Check now"}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="max-sm:min-h-11"
            aria-expanded={pasting}
            onClick={() => setPasting(!pasting)}
          >
            Paste a list
          </Button>
        </div>
        {pasting && (
          <form
            className="space-y-2"
            onSubmit={(e) => {
              e.preventDefault()
              list.mutate(pasted, {
                onSuccess: () => {
                  setPasted("")
                  setPasting(false)
                },
              })
            }}
          >
            <Label htmlFor={`${id}-list`}>
              For a server without internet: the content of license.json
            </Label>
            <Textarea
              id={`${id}-list`}
              value={pasted}
              onChange={(e) => setPasted(e.target.value)}
              rows={3}
              spellCheck={false}
              autoComplete="off"
              className="font-mono text-xs break-all"
            />
            <Button
              type="submit"
              size="sm"
              variant="outline"
              className="max-sm:min-h-11"
              disabled={!pasted.trim() || list.isPending}
            >
              Save list
            </Button>
          </form>
        )}
      </div>
    </section>
  )
}

function Choice({
  checked,
  onChange,
  hint,
  children,
}: {
  checked: boolean
  onChange: (checked: boolean) => void
  hint?: string
  children: React.ReactNode
}) {
  return (
    <label className="flex min-h-11 cursor-pointer items-start gap-2 py-1.5 text-sm text-foreground sm:min-h-8">
      <Checkbox
        className="mt-0.5"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span className="space-y-0.5">
        <span className="block">{children}</span>
        {hint && (
          <span className="block text-xs text-muted-foreground">{hint}</span>
        )}
      </span>
    </label>
  )
}
