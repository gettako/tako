"use client"

import * as React from "react"
import {
  CircleNotchIcon,
  ShieldCheckIcon,
  FloppyDiskIcon,
} from "@phosphor-icons/react"

import { Field, FieldLabel } from "@/components/ui/field"
import { AttackLabel } from "@/components/fugu/attack-label"
import { FuguEventTable } from "@/components/fugu/fugu-event-table"
import { OpenPortsWarning } from "@/components/services/open-ports-warning"
import { ProxyAddressWarning } from "@/components/services/proxy-address-warning"
import { SkipRuleDialog } from "@/components/services/skip-rule-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { Textarea } from "@/components/ui/textarea"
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
  describeApplying,
  describeChecks,
  describeRule,
  fuguSettings,
  FUGU_PROFILES,
  isOwnRule,
  parseAllowList,
  parseLines,
} from "@/lib/fugu"
import { formatSpan } from "@/lib/health-history"
import { isAdminRole } from "@/lib/roles"
import type {
  FuguEvent,
  FuguExclusion,
  FuguMode,
  FuguProfile,
  FuguSettings,
  ServiceFugu,
} from "@/services/fugu.service"
import type { ProjectService } from "@/types/platform"

const MODES: { id: FuguMode; label: string; hint: string }[] = [
  { id: "off", label: "Off", hint: "Requests are not checked." },
  {
    id: "monitor",
    label: "Monitor",
    hint: "All requests pass. The list below shows what Block would stop.",
  },
  { id: "block", label: "Block", hint: "Attacks get a 403 error page." },
]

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

type FuguList = "allow" | "blockPaths" | "blockAgents"

const LISTS: { id: FuguList; label: string; example: string; wide?: true }[] = [
  {
    id: "blockPaths",
    label: "Paths to refuse, with everything below them",
    example: "/wp-admin\n/.env",
  },
  {
    id: "blockAgents",
    label: "User agents to refuse, by a part of their name",
    example: "sqlmap\nnikto",
  },
  {
    id: "allow",
    label: "Addresses that are never checked",
    example: "203.0.113.7\n198.51.100.0/24",
    wide: true,
  },
]

export function ServiceFuguTab({ service }: { service: ProjectService }) {
  const { currentUser } = usePlatformData()
  const query = useServiceFugu(service.id)
  const canEdit = isAdminRole(currentUser.role)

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
      <SettingsPanel
        key={service.id}
        service={service}
        saved={query.data}
        canEdit={canEdit}
      />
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
      <EventsPanel
        serviceId={service.id}
        saved={query.data}
        canEdit={canEdit}
      />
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

function SettingsPanel({
  service,
  saved,
  canEdit,
}: Omit<PanelProps, "serviceId"> & { service: ProjectService }) {
  // Only what was touched. The rest follows the server.
  const [edits, setEdits] = React.useState<
    Partial<Omit<FuguSettings, FuguList | "exclusions">> &
      Partial<Record<FuguList, string>>
  >({})
  const save = useSaveServiceFugu(service.id)
  const listId = React.useId()

  const { allow, blockPaths, blockAgents, ...choices } = edits
  const next: FuguSettings = {
    ...fuguSettings(saved),
    ...choices,
    ...(allow !== undefined && { allow: parseAllowList(allow) }),
    ...(blockPaths !== undefined && { blockPaths: parseLines(blockPaths) }),
    ...(blockAgents !== undefined && { blockAgents: parseLines(blockAgents) }),
  }
  const dirty = JSON.stringify(next) !== JSON.stringify(fuguSettings(saved))
  const locked = !canEdit || save.isPending

  const edit = (change: typeof edits) => {
    save.reset()
    setEdits((now) => ({ ...now, ...change }))
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty && !locked) {
          save.mutate(next, { onSuccess: () => setEdits({}) })
        }
      }}
      className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Fugu"
        badge={
          saved.node.applying && (
            <output className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <CircleNotchIcon
                aria-hidden="true"
                className="size-3.5 animate-spin"
              />
              {describeApplying(saved.node)}
            </output>
          )
        }
        action={
          canEdit && (
            <Button
              type="submit"
              variant="outline"

              disabled={!dirty || locked}
              className="max-sm:min-h-11 max-sm:w-full"
            >
              <FloppyDiskIcon />
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          )
        }
      />

      {save.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("save the Fugu settings", save.error)}
        </p>
      )}

      {saved.checks && (
        <p className="text-xs text-muted-foreground tabular-nums">
          {describeChecks(saved.checks)}
        </p>
      )}
      {next.mode !== "off" && (
        <OpenPortsWarning ports={service.openPorts ?? []} without="Fugu" />
      )}
      {next.mode === "block" && next.ban && (
        <ProxyAddressWarning service={service} kind="fugu" />
      )}

      <div className="grid gap-6 lg:grid-cols-2">
        <Choice
          label="Mode"
          options={MODES}
          value={next.mode}
          onChange={(mode) => edit({ mode })}
          disabled={locked}
          hint={MODES.find((m) => m.id === next.mode)?.hint}
        />
        <Choice
          label="Rules"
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
        {LISTS.map(({ id, label, example, wide }) => (
          <Field key={id} className={wide ? "lg:col-span-2" : undefined}>
            <FieldLabel htmlFor={`${listId}-${id}`} className="text-xs">
              {label}
            </FieldLabel>
            <Textarea
              id={`${listId}-${id}`}
              value={edits[id] ?? saved[id].join("\n")}
              onChange={(e) => edit({ [id]: e.target.value })}
              readOnly={!canEdit}
              disabled={save.isPending}
              rows={3}
              spellCheck={false}
              placeholder={`For example:\n${example}`}
              className="font-mono text-base sm:text-xs"
            />
          </Field>
        ))}
      </div>
    </form>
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
        Banned addresses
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
        Skipped rules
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
            ? "Choose Monitor or Block to have the requests checked."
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
          Caught requests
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
