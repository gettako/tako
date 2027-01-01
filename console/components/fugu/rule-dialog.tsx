"use client"

import * as React from "react"
import {
  CheckCircleIcon,
  PlusIcon,
  ProhibitIcon,
  ShieldCheckIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { CountryPicker } from "@/components/fugu/country-picker"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import { useSaveFuguRule } from "@/hooks/use-fugu"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { failureMessage } from "@/lib/failure"
import { MANUAL_BANS } from "@/lib/fugu"
import {
  operatorOf,
  operatorOptions,
  readOperator,
  RULE_FIELDS,
  shortNetwork,
} from "@/lib/fugu-rules"
import { hasFeature } from "@/lib/tako-pro"
import { cn } from "@/lib/utils"
import type {
  FuguCondition,
  FuguField,
  FuguOwnRule,
} from "@/services/fugu.service"

const FIELDS = Object.entries(RULE_FIELDS).map(([value, { label }]) => ({
  value,
  label,
}))

const ACTIONS = [
  {
    id: "allow",
    label: "Allow",
    icon: CheckCircleIcon,
    color: "text-emerald-500",
  },
  { id: "deny", label: "Deny", icon: ProhibitIcon, color: "text-destructive" },
] as const

const KEEP = "keep"

/** Its value is a list, which no other operator understands. */
const isListed = (is: FuguCondition["is"]) => is === "country" || is === "asn"

/** A condition while someone writes it. */
type Draft = FuguCondition & { key: number }

let lastKey = 0
const toDraft = (condition: FuguCondition): Draft => ({
  ...condition,
  key: ++lastKey,
  value:
    condition.field === "ip" ? shortNetwork(condition.value) : condition.value,
})
const emptyCondition = () => toDraft({ field: "ip", is: "equal", value: "" })

/** Adds a rule, or changes one. */
export function RuleDialog({
  rule,
  hasOthers,
  serviceId,
  onClose,
}: {
  rule?: FuguOwnRule
  /** Whether a new rule can go before or after another one. */
  hasOthers: boolean
  /** What a new rule is for at first. */
  serviceId?: string
  onClose: () => void
}) {
  const { services } = usePlatformData()
  const id = React.useId()
  const save = useSaveFuguRule()
  const isPro = hasFeature(useTakoPro().data?.status, "network-rules")
  const asksPosition = !rule && hasOthers
  const [name, setName] = React.useState(rule?.name ?? "")
  const [action, setAction] = React.useState(rule?.action ?? "deny")
  const [enabled, setEnabled] = React.useState(rule?.enabled ?? true)
  const [service, setService] = React.useState(
    (rule ? rule.serviceId : serviceId) ?? ""
  )
  const [position, setPosition] = React.useState("last")
  const [minutes, setMinutes] = React.useState(rule?.until ? KEEP : "0")
  const [any, setAny] = React.useState<{ key: number; all: Draft[] }[]>(() =>
    (rule?.any.map((group) => group.map(toDraft)) ?? [[emptyCondition()]]).map(
      (all) => ({ key: ++lastKey, all })
    )
  )

  const editGroup = (key: number, change: (all: Draft[]) => Draft[]) => {
    save.reset()
    setAny((now) =>
      now.map((g) => (g.key === key ? { ...g, all: change(g.all) } : g))
    )
  }
  const complete =
    name.trim() && any.every((g) => g.all.every((c) => c.value.trim()))

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-4xl">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            if (!complete || save.isPending) return
            save.mutate(
              {
                id: rule?.id,
                name: name.trim(),
                action,
                enabled,
                serviceId: service || undefined,
                any: any.map((g) =>
                  g.all.map(({ field, is, not, value }) => ({
                    field,
                    is,
                    not,
                    value,
                  }))
                ),
                minutes: minutes === KEEP ? undefined : Number(minutes),
                position: position === "first" ? 0 : undefined,
              },
              { onSuccess: onClose }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldCheckIcon className="size-4 shrink-0 text-primary" />
              {rule ? "Edit Rule" : "Add Rule"}
            </DialogTitle>
          </DialogHeader>

          <div className="-mx-1 max-h-[65vh] space-y-5 overflow-y-auto px-1 py-1">
            <fieldset className="grid grid-cols-2 gap-3">
              <legend className="sr-only">Action</legend>
              {ACTIONS.map(({ id: value, label, icon: Icon, color }) => {
                const chosen = (action === "deny") === (value === "deny")
                return (
                  <label
                    key={value}
                    className={cn(
                      "relative flex min-h-11 cursor-pointer items-center gap-2 border px-3 text-sm transition-colors has-focus-visible:ring-1 has-focus-visible:ring-ring",
                      chosen
                        ? "border-primary bg-primary/5 font-medium text-foreground"
                        : "border-border text-muted-foreground hover:text-foreground"
                    )}
                  >
                    <Checkbox
                      type="radio"
                      className="absolute inset-0 size-full opacity-0"
                      name={`${id}-action`}
                      checked={chosen}
                      onChange={() => setAction(value)}
                    />
                    <Icon className={cn("size-4", color)} />
                    {label}
                  </label>
                )
              })}
            </fieldset>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field className={cn(!asksPosition && "sm:col-span-2")}>
                <FieldLabel htmlFor={`${id}-name`} className="text-xs">
                  Name
                </FieldLabel>
                <Input
                  id={`${id}-name`}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  maxLength={100}
                  autoComplete="off"
                />
              </Field>
              {asksPosition && (
                <Field>
                  <FieldLabel htmlFor={`${id}-position`} className="text-xs">
                    Position
                  </FieldLabel>
                  <SearchableSelect
                    id={`${id}-position`}
                    value={position}
                    onChange={setPosition}
                    options={[
                      { value: "last", label: "Last" },
                      { value: "first", label: "First" },
                    ]}
                  />
                </Field>
              )}
              <Field>
                <FieldLabel htmlFor={`${id}-service`} className="text-xs">
                  Service
                </FieldLabel>
                <SearchableSelect
                  id={`${id}-service`}
                  value={service}
                  onChange={setService}
                  options={[
                    { value: "", label: "All services" },
                    ...services.map((s) => ({ value: s.id, label: s.name })),
                  ]}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-ends`} className="text-xs">
                  Lasts
                </FieldLabel>
                <SearchableSelect
                  id={`${id}-ends`}
                  value={minutes}
                  onChange={setMinutes}
                  options={[
                    ...(rule?.until
                      ? [
                          {
                            value: KEEP,
                            label: `Until ${new Date(rule.until).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}`,
                          },
                        ]
                      : []),
                    ...MANUAL_BANS,
                  ]}
                />
              </Field>
            </div>

            <div className="space-y-3">
              {any.map((group, g) => (
                <React.Fragment key={group.key}>
                  {g > 0 && (
                    <p className="text-center text-xs font-medium text-muted-foreground">
                      OR
                    </p>
                  )}
                  <fieldset className="space-y-3 bg-muted/50 p-3 sm:p-4">
                    <legend className="sr-only">Condition group {g + 1}</legend>
                    {group.all.map((condition, c) => (
                      <ConditionRow
                        key={condition.key}
                        condition={condition}
                        first={c === 0}
                        operators={operatorOptions(condition.field, {
                          isPro,
                          denies: action === "deny",
                        })}
                        onChange={(change) =>
                          editGroup(group.key, (all) =>
                            all.map((x) =>
                              x.key === condition.key ? { ...x, ...change } : x
                            )
                          )
                        }
                        onRemove={
                          group.all.length > 1
                            ? () =>
                                editGroup(group.key, (all) =>
                                  all.filter((x) => x.key !== condition.key)
                                )
                            : undefined
                        }
                      />
                    ))}
                    <div className="flex flex-wrap justify-between gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="max-sm:min-h-11"
                        onClick={() =>
                          editGroup(group.key, (all) => [
                            ...all,
                            emptyCondition(),
                          ])
                        }
                      >
                        <PlusIcon />
                        Add AND Condition
                      </Button>
                      {any.length > 1 && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="text-muted-foreground hover:text-destructive max-sm:min-h-11"
                          onClick={() =>
                            setAny((now) =>
                              now.filter((x) => x.key !== group.key)
                            )
                          }
                        >
                          Remove Group
                        </Button>
                      )}
                    </div>
                  </fieldset>
                </React.Fragment>
              ))}
              <Button
                type="button"
                variant="outline"
                className="w-full max-sm:min-h-11"
                onClick={() =>
                  setAny((now) => [
                    ...now,
                    { key: ++lastKey, all: [emptyCondition()] },
                  ])
                }
              >
                <PlusIcon />
                Add OR Condition
              </Button>
            </div>

            {any.some((g) => g.all.some((c) => isListed(c.is))) && (
              <p className="text-xs text-muted-foreground">
                A VPN gets around countries and networks.
              </p>
            )}

            <div className="space-y-1">
              {action !== "deny" && (
                <label className="flex min-h-11 cursor-pointer items-center gap-2 text-xs text-foreground sm:min-h-7">
                  <Checkbox
                    checked={action === "watch"}
                    onChange={(e) =>
                      setAction(e.target.checked ? "watch" : "allow")
                    }
                  />
                  Keep checking, and log attacks
                </label>
              )}
              <label className="flex min-h-11 cursor-pointer items-center gap-2 text-xs text-foreground sm:min-h-7">
                <Checkbox
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                />
                Enabled
              </label>
            </div>
          </div>

          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {failureMessage("save the rule", save.error)}
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              className="max-sm:min-h-11"
              disabled={!complete || save.isPending}
            >
              {save.isPending ? "Saving..." : rule ? "Save Rule" : "Add Rule"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ConditionRow({
  condition,
  first,
  operators,
  onChange,
  onRemove,
}: {
  condition: Draft
  first: boolean
  operators: SelectOption[]
  onChange: (change: Partial<Draft>) => void
  onRemove?: () => void
}) {
  const { field, is, value: text } = condition
  const id = React.useId()
  // The labels of the first row name the columns below it too.
  const label = cn("text-xs", !first && "sm:sr-only")
  return (
    <div className="grid items-start gap-3 max-sm:border-b max-sm:border-border max-sm:pb-3 sm:grid-cols-[10rem_12rem_1fr_auto]">
      <Field>
        <FieldLabel htmlFor={`${id}-field`} className={label}>
          Match
        </FieldLabel>
        <SearchableSelect
          id={`${id}-field`}
          value={field}
          onChange={(value) => {
            const next = value as FuguField
            onChange({
              field: next,
              is: RULE_FIELDS[next].is[0],
              not: undefined,
              value: "",
            })
          }}
          options={FIELDS}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-operator`} className={label}>
          Operator
        </FieldLabel>
        <SearchableSelect
          id={`${id}-operator`}
          value={operatorOf(condition)}
          onChange={(value) => {
            const next = readOperator(value)
            const keeps = !isListed(is) && !isListed(next.is)
            onChange({
              not: undefined,
              ...next,
              ...(!keeps && next.is !== is && { value: "" }),
            })
          }}
          options={operators}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-value`} className={label}>
          Value
        </FieldLabel>
        {is === "country" ? (
          <CountryPicker
            id={`${id}-value`}
            value={text}
            onChange={(value) => onChange({ value })}
          />
        ) : (
          <Input
            id={`${id}-value`}
            value={text}
            onChange={(e) => onChange({ value: e.target.value })}
            autoComplete="off"
            maxLength={500}
            spellCheck={false}
            autoCapitalize="none"
            placeholder={
              is === "in"
                ? "192.0.2.0/24"
                : is === "asn"
                  ? "AS64500, AS64501"
                  : RULE_FIELDS[field].example
            }
            className="font-mono"
          />
        )}
      </Field>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className={cn(
          "text-muted-foreground hover:text-destructive",
          first && "sm:mt-6",
          !onRemove && "invisible max-sm:hidden"
        )}
        title="Remove Condition"
        aria-label="Remove Condition"
        disabled={!onRemove}
        onClick={onRemove}
      >
        <TrashIcon />
      </Button>
    </div>
  )
}
