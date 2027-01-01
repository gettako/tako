"use client"

import * as React from "react"
import {
  ArrowsClockwiseIcon,
  BellIcon,
  BrowserIcon,
  ChartBarIcon,
  FileTextIcon,
  ListChecksIcon,
  UserCheckIcon,
  FloppyDiskIcon,
} from "@phosphor-icons/react"

import { AddonUpdate } from "@/components/fugu/addon-update"
import { Field, FieldLabel } from "@/components/ui/field"
import { UninstallDialog } from "@/components/nodes/uninstall-fugu-dialog"
import { LogoField, logoSource } from "@/components/status-pages/logo-field"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import {
  LicenseListDialog,
  TakoProLicenseDialog,
  Working,
} from "@/components/settings/tako-pro-license-dialog"
import { Button, buttonVariants } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import {
  useActivateTakoPro,
  useCheckTakoPro,
  usePasteLicenseList,
  useTakoPro,
  useRemoveTakoPro,
  useSaveTakoProSettings,
  useUpdateTakoPro,
} from "@/hooks/use-tako-pro"
import { usePlatformData } from "@/context/platform-data-context"
import { formatRelativeTime } from "@/lib/adapters"
import {
  describeLicense,
  hasFeature,
  mainBrand,
  orderUrl,
  prettyJson,
  trialUrl,
  type LicenseFacts,
} from "@/lib/tako-pro"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { TakoProStatus } from "@/services/tako-pro.service"

const FEATURES = [
  [
    FileTextIcon,
    "A weekly and monthly PDF report for each project, with your own name and logo",
  ],
  [UserCheckIcon, "Rules that stop honest visitors by mistake, found for you"],
  [BellIcon, "A message when attacks peak or a service becomes slow"],
  [ChartBarIcon, "Statistics for 13 months, without visitor addresses"],
  [ListChecksIcon, "One skipped rule for many services at once"],
  [
    BrowserIcon,
    "Public status pages with your own name, logo and domain, past outages, and emails to subscribers",
  ],
] as const

const ONLINE = [
  {
    id: "check-in",
    label: "Check in once a day",
    hint: "Reports the nodes in use and the versions. Renewals arrive without pasting.",
  },
  {
    id: "file",
    label: "Only load the list of revoked licenses, once a week",
    hint: "The request carries no license and no ID.",
  },
  {
    id: "off",
    label: "No contact",
    hint: "You paste renewals and the list yourself.",
  },
] as const

const BUTTON = "max-sm:min-h-11"

export function TakoProPanel() {
  const query = useTakoPro()
  const activate = useActivateTakoPro()
  const remove = useRemoveTakoPro()
  const check = useCheckTakoPro()
  const update = useUpdateTakoPro()
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const [dialog, setDialog] = React.useState<"license" | "uninstall" | null>(
    null
  )
  const pro = query.data

  if (!pro) {
    return query.error ? (
      <LoadError what="Tako Pro" query={query} />
    ) : (
      <p className="text-xs text-muted-foreground">Loading...</p>
    )
  }

  const { status } = pro
  const license = isAdmin && status ? describeLicense(status) : undefined
  const working =
    activate.isPending || (pro.installed && !status && !pro.error)
      ? status
        ? "Checking the license..."
        : "Installing Tako Pro..."
      : ""
  // The dialog shows its own error while it is open.
  const error =
    remove.error?.message ??
    (activate.isPending
      ? ""
      : (dialog === "license" ? "" : activate.error?.message) ||
        pro.error ||
        (isAdmin && !license ? status?.error : "") ||
        (status?.phase === "revoked" ? "The license was revoked." : ""))

  const openLicense = () => {
    if (!activate.isPending) activate.reset()
    setDialog("license")
  }
  const uninstall = isAdmin && pro.installed && (
    <Button
      type="button"
      size="sm"
      variant="outline"
      className={cn(BUTTON, "text-destructive hover:text-destructive")}
      disabled={
        activate.isPending ||
        remove.isPending ||
        update.isPending ||
        pro.update?.updating
      }
      onClick={() => setDialog("uninstall")}
    >
      {remove.isPending ? "Uninstalling..." : "Uninstall Tako Pro"}
    </Button>
  )
  const scope = (
    <p className="text-xs text-muted-foreground">
      The license covers Tako and Fugu, not CrowdSec or its blocklists.
    </p>
  )
  const messages = (
    <>
      {pro.installed && pro.update && !remove.isPending && (
        <AddonUpdate
          name="Tako Pro"
          update={pro.update}
          change={update}
          interrupts="Status pages do not answer for some seconds."
          canUpdate={isAdmin && !pro.applying && !activate.isPending}
        />
      )}
      {error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {error}
        </p>
      )}
      {working && dialog !== "license" && <Working>{working}</Working>}
    </>
  )

  return (
    <div className="space-y-6">
      {license ? (
        <section className="border border-border bg-card">
          <h2 className="sr-only">Tako Pro</h2>
          <Figures license={license} />
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-4 border-t border-border p-5 sm:px-6">
            <div className="min-w-0 space-y-1.5">
              {license.notes.map((note) => (
                <p key={note} className="text-sm text-foreground">
                  {note}
                </p>
              ))}
              {scope}
              {messages}
            </div>
            <div className="flex flex-wrap gap-2">
              {status?.online === "check-in" && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className={BUTTON}
                  disabled={check.isPending}
                  onClick={() => check.mutate()}
                >
                  <ArrowsClockwiseIcon />
                  {check.isPending ? "Refreshing..." : "Refresh License"}
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className={BUTTON}
                onClick={openLicense}
              >
                Replace License
              </Button>
              {uninstall}
            </div>
          </div>
        </section>
      ) : (
        <section className="grid border border-border bg-card lg:grid-cols-[3fr_2fr]">
          <div className="space-y-4 p-5 sm:p-6">
            <h2 className="text-sm font-semibold text-foreground">Tako Pro</h2>
            <ul className="space-y-3 text-sm text-foreground">
              {FEATURES.map(([Icon, text]) => (
                <li key={text} className="flex items-start gap-3">
                  <Icon
                    aria-hidden="true"
                    className="mt-0.5 size-4 shrink-0 text-muted-foreground"
                  />
                  {text}
                </li>
              ))}
            </ul>
            <p className="text-xs text-muted-foreground">
              <a
                href="https://docs.gettako.dev/tako-pro"
                target="_blank"
                rel="noopener noreferrer"
                className="underline underline-offset-4"
              >
                See what is planned
              </a>
            </p>
          </div>
          <div className="flex flex-col justify-center gap-3 border-t border-border p-5 sm:p-6 lg:border-t-0 lg:border-l">
            {isAdmin ? (
              <>
                <a
                  href={orderUrl(pro.installationId)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={cn(buttonVariants(), BUTTON)}
                >
                  Get a License
                </a>
                <Button
                  type="button"

                  variant="outline"
                  className={BUTTON}
                  onClick={openLicense}
                >
                  I Have a License
                </Button>
                <a
                  href={trialUrl(pro.installationId)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={cn(buttonVariants({ variant: "ghost" }), BUTTON)}
                >
                  Start a Trial
                </a>
                {uninstall}
              </>
            ) : (
              <p className="text-sm text-foreground">
                {status?.pro
                  ? "Tako Pro is active here."
                  : "An admin can add a license here."}
              </p>
            )}
            {messages}
            {scope}
          </div>
        </section>
      )}

      {isAdmin && status?.licenseId && (
        <Settings
          // Fresh fields when someone else saved other settings.
          key={JSON.stringify([
            status.reportName,
            status.weeklyOff,
            status.slowOff,
            status.online,
            status.logo,
          ])}
          status={status}
          check={check}
          hasRefresh={Boolean(license) && status.online === "check-in"}
        />
      )}

      {dialog === "license" && (
        <TakoProLicenseDialog
          pro={pro}
          activate={activate}
          working={working}
          replace={!!license}
          // It can succeed after another dialog took its place.
          onClose={() => setDialog((now) => (now === "license" ? null : now))}
        />
      )}
      {dialog === "uninstall" && (
        <UninstallDialog
          title="Uninstall Tako Pro?"
          description="Reports, the review, alerts and status pages end. Fugu keeps using your current rules and settings."
          keep="The reports, the statistics and the status pages stay. They are back when you activate a license again."
          purge="Also deletes the license, the reports, the statistics, the status pages with their subscribers, and the image. This cannot be undone."
          onConfirm={(choice) => remove.mutate(choice === "purge")}
          onClose={() => setDialog(null)}
        />
      )}
    </div>
  )
}

function Figures({ license }: { license: LicenseFacts }) {
  return (
    <dl className="tk-metrics grid sm:grid-cols-3">
      {[
        { label: "Plan", value: license.plan },
        { label: license.dateLabel, value: license.date, warn: license.warn },
        { label: "Nodes in use", value: license.nodes },
      ].map(({ label, value, warn }) => (
        <div key={label} className="space-y-2 p-5 sm:px-6">
          <dt className="text-xs font-medium text-foreground">{label}</dt>
          <dd
            className={cn(
              "font-heading text-xl font-bold tabular-nums",
              warn ? "text-destructive" : "text-foreground"
            )}
          >
            {value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Settings({
  status,
  check,
  hasRefresh,
}: {
  status: TakoProStatus
  check: ReturnType<typeof useCheckTakoPro>
  /** The button that checks in is already beside the license. */
  hasRefresh: boolean
}) {
  const save = useSaveTakoProSettings()
  const list = usePasteLicenseList()
  const [name, setName] = React.useState(status.reportName)
  // Undefined keeps the stored logo, and empty removes it.
  const [logo, setLogo] = React.useState<string>()
  const [weekly, setWeekly] = React.useState(!status.weeklyOff)
  const [slow, setSlow] = React.useState(!status.slowOff)
  const [online, setOnline] = React.useState(status.online)
  const [pasting, setPasting] = React.useState(false)
  const id = React.useId()
  const changed =
    name.trim() !== status.reportName ||
    weekly === status.weeklyOff ||
    slow === Boolean(status.slowOff) ||
    online !== status.online ||
    logo !== undefined
  const hasBrand = hasFeature(status, "brand")
  const checkError = check.error?.message ?? status.checkError
  const nameField = (label: string) => (
    <Field>
      <FieldLabel htmlFor={`${id}-name`} className="text-xs">
        {label}
      </FieldLabel>
      <Input
        id={`${id}-name`}
        className="sm:max-w-sm"
        value={name}
        maxLength={80}
        onChange={(e) => setName(e.target.value)}
      />
    </Field>
  )
  const row =
    "flex flex-wrap items-center justify-between gap-x-6 gap-y-3 py-4 text-sm text-foreground"

  return (
    <section className="border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader title="Settings" />

      <form
        className="divide-y divide-border"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({
            reportName: name.trim(),
            weeklyOff: !weekly,
            slowOff: !slow,
            online,
            ...(logo !== undefined && { logo }),
          })
        }}
      >
        {hasBrand ? (
          <div className="py-4">
            <fieldset>
              <legend className="mb-3 text-xs font-medium text-foreground">
                Main brand for reports and status pages
              </legend>
              <div className="grid gap-5 sm:grid-cols-2">
                {nameField("Name")}
                <LogoField
                  src={logoSource(logo, mainBrand(status).logo)}
                  onChange={setLogo}
                />
              </div>
            </fieldset>
          </div>
        ) : (
          <div className="py-4">{nameField("Your name on reports")}</div>
        )}

        <label className={cn(row, "cursor-pointer flex-nowrap")}>
          Send a summary every Monday to the notification channels
          <Checkbox
            checked={weekly}
            onChange={(e) => setWeekly(e.target.checked)}
          />
        </label>

        {hasFeature(status, "slow-alerts") && (
          <label className={cn(row, "cursor-pointer flex-nowrap")}>
            Send a message when a service on a status page becomes slow
            <Checkbox
              checked={slow}
              onChange={(e) => setSlow(e.target.checked)}
            />
          </label>
        )}

        <div className="space-y-4 py-4">
          <fieldset className="space-y-3">
            <legend className="mb-3 text-xs font-medium text-foreground">
              Contact with gettako.dev
            </legend>
            {ONLINE.map((choice) => (
              <label
                key={choice.id}
                className="flex cursor-pointer items-start gap-2.5 text-sm text-foreground max-sm:min-h-11"
              >
                <Checkbox
                  type="radio"
                  name={`${id}-online`}
                  className="mt-0.5"
                  checked={online === choice.id}
                  onChange={() => setOnline(choice.id)}
                />
                <span className="space-y-1">
                  <span className="block">{choice.label}</span>
                  <span className="block text-xs text-muted-foreground">
                    {choice.hint}
                  </span>
                </span>
              </label>
            ))}
          </fieldset>
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
            <p className="text-xs text-muted-foreground">
              {status.checkedAt
                ? `Last contact ${formatRelativeTime(status.checkedAt).toLowerCase()}`
                : "No contact so far"}
            </p>
            <div className="flex flex-wrap gap-2">
              {status.online !== "off" && !hasRefresh && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className={BUTTON}
                  disabled={check.isPending}
                  onClick={() => check.mutate()}
                >
                  {check.isPending ? "Checking..." : "Check Now"}
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className={BUTTON}
                onClick={() => {
                  if (!list.isPending) list.reset()
                  setPasting(true)
                }}
              >
                Paste a List
              </Button>
            </div>
          </div>
          {checkError && !check.isPending && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {checkError} Tako Pro keeps working.
            </p>
          )}
          {status.lastSent && (
            <details className="text-xs text-muted-foreground">
              <summary className="cursor-pointer text-foreground max-sm:py-3">
                What was sent last
              </summary>
              <pre className="mt-2 overflow-x-auto border border-border bg-muted/40 p-3 font-mono">
                {prettyJson(status.lastSent)}
              </pre>
            </details>
          )}
        </div>

        <div className="space-y-3 pt-4">
          {save.error && (
            <p role="alert" className="text-xs text-destructive">
              {save.error.message}
            </p>
          )}
          <Button
            type="submit"

            className="max-sm:min-h-11 max-sm:w-full"
            disabled={!changed || save.isPending}
          >
            <FloppyDiskIcon />
            {save.isPending ? "Saving..." : "Save"}
          </Button>
        </div>
      </form>

      {pasting && (
        <LicenseListDialog list={list} onClose={() => setPasting(false)} />
      )}
    </section>
  )
}
