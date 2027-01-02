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
import { LicenseUpdates } from "@/components/settings/license-updates"
import {
  InstallationId,
  TakoProLicenseDialog,
  Working,
} from "@/components/settings/tako-pro-license-dialog"
import { Button, buttonVariants } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { useFuguRules, useFuguSharing } from "@/hooks/use-fugu"
import {
  useActivateTakoPro,
  useCheckTakoPro,
  useTakoPro,
  useRemoveTakoPro,
  useReportMailings,
  useSaveTakoProSettings,
  useStatusPages,
  useUpdateTakoPro,
} from "@/hooks/use-tako-pro"
import { usePlatformData } from "@/context/platform-data-context"
import {
  describeLicense,
  describeStopped,
  hasFeature,
  mainBrand,
  orderUrl,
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
  // An installation has one trial, and none after a license. Without Tako Pro nothing here knows of one.
  const canTry = !status || status.phase === "none"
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
              {status?.phase === "ended" && <Stopped />}
              {license.notes.map((note) => (
                <p key={note} className="text-sm text-foreground">
                  {note}
                </p>
              ))}
              {scope}
              {messages}
            </div>
            <div className="flex flex-wrap gap-2">
              <a
                href={orderUrl(pro.installationId)}
                target="_blank"
                rel="noopener noreferrer"
                className={cn(buttonVariants({ size: "sm" }), BUTTON)}
              >
                {license.hasNoGrace ? "Get a License" : "Renew or Add Nodes"}
              </a>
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
            </div>
          </div>
          <div className="border-t border-border px-5 py-4 sm:px-6">
            <InstallationId label="Installation ID" id={pro.installationId} />
          </div>
          {status && (
            <div className="border-t border-border">
              <LicenseUpdates status={status} check={check} hasRefresh />
            </div>
          )}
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
                {canTry && (
                  <div className="space-y-2">
                    <a
                      href={trialUrl(pro.installationId)}
                      target="_blank"
                      rel="noopener noreferrer"
                      className={cn(buttonVariants(), BUTTON, "w-full")}
                    >
                      Start a Trial
                    </a>
                    <p className="text-center text-xs text-muted-foreground">
                      14 days, all features
                    </p>
                  </div>
                )}
                <a
                  href={orderUrl(pro.installationId)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={cn(
                    buttonVariants({ variant: canTry ? "outline" : "default" }),
                    BUTTON
                  )}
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
          <div className="grid gap-5 border-t border-border p-5 sm:grid-cols-2 sm:gap-6 sm:p-6 lg:col-span-2">
            <Example
              caption="Example of a client report"
              dark="report"
              light="report"
            />
            <Example
              caption="Example of a public status page"
              light="status-page-light"
              dark="status-page-dark"
            />
          </div>
        </section>
      )}

      {isAdmin && status?.licenseId && (
        <>
          {!license && (
            <section className="border border-border bg-card">
              <LicenseUpdates status={status} check={check} />
            </section>
          )}
          <BrandForm
            // Fresh fields when someone else saved another brand.
            key={JSON.stringify([status.reportName, status.logo])}
            status={status}
          />
        </>
      )}

      {license && uninstall}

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

/** A picture of what Tako Pro made for an invented client. */
function Example({
  caption,
  light,
  dark,
}: {
  caption: string
  light: string
  dark: string
}) {
  const picture = (name: string, className?: string) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img
      src={`/images/tako-pro/${name}.webp`}
      alt=""
      width={1400}
      height={1000}
      className={cn("h-auto w-full rounded-lg border border-border", className)}
    />
  )
  return (
    <figure className="min-w-0 space-y-2">
      {light === dark ? (
        picture(light)
      ) : (
        <>
          {picture(light, "dark:hidden")}
          {picture(dark, "hidden dark:block")}
        </>
      )}
      <figcaption className="text-xs text-muted-foreground">
        {caption}
      </figcaption>
    </figure>
  )
}

/** What stands still since the end of the license. */
function Stopped() {
  const pages = useStatusPages(true).data?.pages.length
  const mailings = useReportMailings(true).data?.mailings.length
  const rules = useFuguRules().data
  const sharesBans = useFuguSharing().data?.enabled
  return describeStopped({ pages, mailings, rules, sharesBans }).map((line) => (
    <p key={line} className="text-sm font-medium text-foreground">
      {line}
    </p>
  ))
}

function Figures({ license }: { license: LicenseFacts }) {
  return (
    <dl className="tk-metrics grid sm:grid-cols-3">
      {[
        { label: "Plan", value: license.plan },
        { label: license.dateLabel, value: license.date, warn: license.warn },
        { label: "Nodes in Use", value: license.nodes },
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

function BrandForm({ status }: { status: TakoProStatus }) {
  const save = useSaveTakoProSettings()
  const [name, setName] = React.useState(status.reportName)
  // Undefined keeps the stored logo, and empty removes it.
  const [logo, setLogo] = React.useState<string>()
  const id = React.useId()
  const changed = name.trim() !== status.reportName || logo !== undefined
  const hasBrand = hasFeature(status, "brand")

  return (
    <section className="border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Brand"
        description={
          hasBrand ? "Shown on reports and status pages." : undefined
        }
      />
      <form
        className="space-y-5 pt-5"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({
            reportName: name.trim(),
            ...(logo !== undefined && { logo }),
          })
        }}
      >
        <div className="grid gap-5 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${id}-name`} className="text-xs">
              {hasBrand ? "Name" : "Your name on reports"}
            </FieldLabel>
            <Input
              id={`${id}-name`}
              className="sm:max-w-sm"
              value={name}
              maxLength={80}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          {hasBrand && (
            <LogoField
              src={logoSource(logo, mainBrand(status).logo)}
              onChange={setLogo}
            />
          )}
        </div>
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
      </form>
    </section>
  )
}
