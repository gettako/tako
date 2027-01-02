"use client"

import * as React from "react"
import {
  FloppyDiskIcon,
  GearIcon,
  ShieldCheckIcon,
} from "@phosphor-icons/react"

import { AttackLabel } from "@/components/fugu/attack-label"
import { FuguEventTable } from "@/components/fugu/fugu-event-table"
import { FuguRulesPanel } from "@/components/fugu/fugu-rules-panel"
import { FuguStatusPanel } from "@/components/services/fugu-status-panel"
import { OpenPortsWarning } from "@/components/services/open-ports-warning"
import { ProxyAddressWarning } from "@/components/services/proxy-address-warning"
import { SkipRuleDialog } from "@/components/services/skip-rule-dialog"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useFuguEvents,
  useLiftFuguBan,
  useSaveServiceFugu,
  useServiceFugu,
} from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import {
  activeRules,
  banOptions,
  describeRule,
  FUGU_MODES,
  fuguSettings,
  FUGU_PROFILES,
  isOwnRule,
} from "@/lib/fugu"
import { formatSpan } from "@/lib/health-history"
import { isAdminRole } from "@/lib/roles"
import type {
  FuguEvent,
  FuguExclusion,
  FuguProfile,
  FuguSettings,
  ServiceFugu,
} from "@/services/fugu.service"
import type { ProjectService } from "@/types/platform"

const PROFILES: { id: FuguProfile; label: string; hint: string }[] = [
  { id: "standard", ...FUGU_PROFILES.standard },
  { id: "strict", ...FUGU_PROFILES.strict },
]

const FAIL_POLICIES = [
  {
    id: "open",
    label: "Pass requests",
    hint: "Visitors reach the service without a check.",
  },
  {
    id: "closed",
    label: "Refuse them",
    hint: "The service is offline until both run again. New rules cause a few seconds of this.",
  },
] as const

export function ServiceFuguTab({ service }: { service: ProjectService }) {
  const { currentUser } = usePlatformData()
  const query = useServiceFugu(service.id)
  const canEdit = isAdminRole(currentUser.role)
  const [isChangingSettings, setIsChangingSettings] = React.useState(false)

  if (!query.data) {
    return query.error ? (
      <LoadError what="the Fugu settings" query={query} />
    ) : (
      <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
        Loading...
      </p>
    )
  }

  return (
    <div className="space-y-6">
      <LoadError what="the Fugu settings" query={query} />
      <FuguStatusPanel
        key={service.id}
        service={service}
        saved={query.data}
        canEdit={canEdit}
        onOpenSettings={() => setIsChangingSettings(true)}
      />
      <EventsPanel
        serviceId={service.id}
        saved={query.data}
        canEdit={canEdit}
      />
      <FuguRulesPanel serviceId={service.id} />
      {query.data.bans.length > 0 && (
        <BansPanel
          serviceId={service.id}
          bans={query.data.bans}
          canEdit={canEdit}
        />
      )}
      {query.data.exclusions.length > 0 && (
        <SkippedRulesPanel
          serviceId={service.id}
          saved={query.data}
          canEdit={canEdit}
        />
      )}
      {isChangingSettings && (
        <SettingsDialog
          service={service}
          saved={query.data}
          canEdit={canEdit}
          onClose={() => setIsChangingSettings(false)}
        />
      )}
    </div>
  )
}

interface PanelProps {
  serviceId: string
  saved: ServiceFugu
  canEdit: boolean
}

function Choice<T extends string>({
  label,
  options,
  value,
  onChange,
  disabled,
  hint,
}: {
  label: string
  options: readonly { id: T; label: string }[]
  value: T
  onChange: (id: T) => void
  disabled: boolean
  hint?: string
}) {
  return (
    <div className="min-w-0 space-y-2">
      <p className="text-sm font-medium text-foreground">{label}</p>
      <Segmented
        label={label}
        options={[...options]}
        value={value}
        onChange={onChange}
        disabled={disabled}
        className="w-full sm:w-fit max-sm:[&_button]:min-h-11"
      />
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

function SettingsDialog({
  service,
  saved,
  canEdit,
  onClose,
}: Omit<PanelProps, "serviceId"> & {
  service: ProjectService
  onClose: () => void
}) {
  // Only what was touched. The rest follows the server.
  const [edits, setEdits] = React.useState<
    Partial<Omit<FuguSettings, "exclusions">>
  >({})
  const save = useSaveServiceFugu(service.id)

  const next: FuguSettings = { ...fuguSettings(saved), ...edits }
  const dirty = JSON.stringify(next) !== JSON.stringify(fuguSettings(saved))
  const locked = !canEdit || save.isPending

  const edit = (change: typeof edits) => {
    save.reset()
    setEdits((now) => ({ ...now, ...change }))
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (dirty && !locked) save.mutate(next, { onSuccess: onClose })
          }}
          className="space-y-5"
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <GearIcon className="size-4 shrink-0" />
              Fugu Settings
            </DialogTitle>
          </DialogHeader>

          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {failureMessage("save the Fugu settings", save.error)}
            </p>
          )}

          {next.mode !== "off" && (
            <OpenPortsWarning ports={service.openPorts ?? []} without="Fugu" />
          )}
          {next.mode === "block" && next.ban && (
            <ProxyAddressWarning service={service} kind="fugu" />
          )}

          <div className="space-y-5">
            <Choice
              label="Mode"
              options={FUGU_MODES}
              value={next.mode}
              onChange={(mode) => edit({ mode })}
              disabled={locked}
              hint={FUGU_MODES.find((m) => m.id === next.mode)?.hint}
            />
            <Choice
              label="Detection"
              options={PROFILES}
              value={next.profile}
              onChange={(profile) => edit({ profile })}
              disabled={locked}
              hint={PROFILES.find((p) => p.id === next.profile)?.hint}
            />
            <Choice
              label="While Fugu or CrowdSec is down"
              options={FAIL_POLICIES}
              value={next.failClosed ? "closed" : "open"}
              onChange={(policy) => edit({ failClosed: policy === "closed" })}
              disabled={locked}
              hint={FAIL_POLICIES[next.failClosed ? 1 : 0].hint}
            />
            <Choice
              label="Ban an address after 10 attacks in a minute"
              options={banOptions(saved.ban)}
              value={next.ban}
              onChange={(ban) => edit({ ban })}
              disabled={locked}
              hint={
                next.ban
                  ? "Shuts out everyone sharing that address. Changing this choice ends the bans that Fugu began."
                  : undefined
              }
            />
          </div>
          {canEdit && (
            <DialogFooter>
              <Button
                type="submit"
                disabled={!dirty || locked}
                className="max-sm:min-h-11"
              >
                <FloppyDiskIcon />
                {save.isPending ? "Saving..." : "Save"}
              </Button>
            </DialogFooter>
          )}
        </form>
      </DialogContent>
    </Dialog>
  )
}

function BansPanel({
  serviceId,
  bans,
  canEdit,
}: Pick<ServiceFugu, "bans"> & Omit<PanelProps, "saved">) {
  const lift = useLiftFuguBan(serviceId)
  const [now, setNow] = React.useState(Date.now)
  React.useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  const left = bans.filter((ban) => Date.parse(ban.until) > now)
  if (left.length === 0) return null

  return (
    <section
      aria-labelledby="fugu-bans"
      className="tk-enter overflow-hidden border border-border bg-card"
    >
      <h2
        id="fugu-bans"
        className="border-b border-border px-5 py-3 text-sm font-medium text-foreground sm:px-6"
      >
        Banned Addresses
      </h2>
      {lift.error && (
        <p role="alert" className="px-5 py-3 text-xs text-destructive sm:px-6">
          {failureMessage("lift the ban", lift.error)}
        </p>
      )}
      <ul className="max-h-72 divide-y divide-border overflow-y-auto">
        {left.map((ban) => (
          <li
            key={ban.address}
            className="flex items-center justify-between gap-3 px-5 py-2.5 text-xs sm:px-6"
          >
            <span className="min-w-0 flex-1 text-muted-foreground">
              <span className="font-mono wrap-anywhere text-foreground">
                {ban.address}
              </span>
              {ban.manual && " by hand"}
            </span>
            <time
              dateTime={ban.until}
              title={`Since ${new Date(ban.since).toLocaleString()}, until ${new Date(ban.until).toLocaleString()}`}
              className="shrink-0 text-muted-foreground tabular-nums"
            >
              {formatSpan(Date.parse(ban.until) - now)} left
            </time>
            {canEdit && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-sm:min-h-11"
                aria-label={`Lift the ban of ${ban.address}`}
                disabled={lift.isPending}
                onClick={() => lift.mutate(ban.id)}
              >
                Lift
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function SkippedRulesPanel({ serviceId, saved, canEdit }: PanelProps) {
  const save = useSaveServiceFugu(serviceId)

  const handleRestore = async (exclusion: FuguExclusion) => {
    const confirmed = await confirmAction({
      title: "Use this rule again?",
      description: `${exclusion.rule} applies to ${exclusion.field ? `${exclusion.field} on ` : ""}${exclusion.path} again.`,
      label: "Use Rule",
    })
    if (!confirmed) return
    save.mutate({
      ...fuguSettings(saved),
      exclusions: saved.exclusions.filter(
        (e) =>
          e.rule !== exclusion.rule ||
          e.path !== exclusion.path ||
          e.field !== exclusion.field
      ),
    })
  }

  return (
    <section
      aria-labelledby="fugu-skipped"
      className="tk-enter overflow-hidden border border-border bg-card"
    >
      <h2
        id="fugu-skipped"
        className="border-b border-border px-5 py-3 text-sm font-medium text-foreground sm:px-6"
      >
        Skipped Rules
      </h2>
      {save.error && (
        <p role="alert" className="px-5 py-3 text-xs text-destructive sm:px-6">
          {failureMessage("change the skipped rules", save.error)}
        </p>
      )}
      <ul className="divide-y divide-border">
        {saved.exclusions.map((exclusion) => (
          <li
            key={`${exclusion.rule} ${exclusion.path} ${exclusion.field}`}
            className="flex items-center justify-between gap-3 px-5 py-2 sm:px-6"
          >
            <div className="min-w-0 text-xs wrap-anywhere">
              <p className="text-foreground">
                <AttackLabel label={describeRule(exclusion.rule)} />{" "}
                <span className="font-mono text-muted-foreground">
                  {exclusion.rule}
                </span>
              </p>
              <p className="font-mono text-foreground">
                {exclusion.path}
                {exclusion.field && `, ${exclusion.field}`}
              </p>
            </div>
            {canEdit && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="shrink-0 max-sm:min-h-11"
                disabled={save.isPending}
                onClick={() => void handleRestore(exclusion)}
                aria-label={`Use Again: ${exclusion.rule} on ${exclusion.path}${exclusion.field ? ` in ${exclusion.field}` : ""}`}
              >
                Use Again
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function EventsPanel({ serviceId, saved, canEdit }: PanelProps) {
  const filters = { service: serviceId }
  const { query, pages } = useFuguEvents(filters)
  const [skipping, setSkipping] = React.useState<FuguEvent | null>(null)
  const events = query.data ?? []

  if (query.data && events.length === 0 && pages.page === 1) {
    return (
      <EmptyState
        icon={ShieldCheckIcon}
        title="No attacks recorded"
        description={
          saved.mode === "off"
            ? "Choose Monitor or Block in Settings to have the requests checked."
            : "Requests that match a rule appear here."
        }
      />
    )
  }

  return (
    <section
      aria-labelledby="fugu-events"
      className="tk-enter overflow-hidden border border-border bg-card"
    >
      <div className="flex items-center justify-between gap-3 border-b border-border px-5 py-3 sm:px-6">
        <h2 id="fugu-events" className="text-sm font-medium text-foreground">
          Caught Requests
        </h2>
      </div>

      {query.error && (
        <div className="p-4">
          <LoadError what="the requests" query={query} />
        </div>
      )}
      {query.isPending && (
        <p className="px-5 py-4 text-xs text-muted-foreground sm:px-6">
          Loading...
        </p>
      )}

      {query.data && (
        <FuguEventTable
          events={events}
          filters={filters}
          pages={pages}
          action={(event) =>
            canEdit &&
            event.rules.some((rule) => !isOwnRule(rule.name)) &&
            (activeRules(event, saved.exclusions).length > 0 ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-md:min-h-11"
                onClick={() => setSkipping(event)}
              >
                Not an Attack
              </Button>
            ) : (
              <span className="whitespace-nowrap text-muted-foreground">
                Rule skipped
              </span>
            ))
          }
        />
      )}

      {skipping && (
        <SkipRuleDialog
          serviceId={serviceId}
          path={skipping.path}
          rules={activeRules(skipping, saved.exclusions)}
          onClose={() => setSkipping(null)}
        />
      )}
    </section>
  )
}
