"use client"

import * as React from "react"
import { Field, FieldLabel } from "@/components/ui/field"
import { ShieldSlashIcon } from "@phosphor-icons/react"

import { AttackLabel } from "@/components/fugu/attack-label"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Segmented } from "@/components/ui/segmented"
import { usePlatformData } from "@/context/platform-data-context"
import { useSkipRules } from "@/hooks/use-fugu"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { describeRule, skippableFields } from "@/lib/fugu"
import type { FuguRule } from "@/services/fugu.service"

type Scope = "field" | "path"

/**
 * Lets honest requests through, by switching rules off for the fields they matched, or for a whole
 * path. With Tako Pro it does so for several services at once.
 */
export function SkipRuleDialog({
  serviceId,
  path: firstPath,
  rules,
  onSaved,
  onClose,
}: {
  serviceId: string
  path: string
  rules: FuguRule[]
  onSaved?: () => void
  onClose: () => void
}) {
  const [chosen, setChosen] = React.useState(() => rules.map((r) => r.name))
  const hasFields = rules.some((rule) => skippableFields(rule).length > 0)
  const [scope, setScope] = React.useState<Scope>(hasFields ? "field" : "path")
  const fieldsOf = (rule: FuguRule) =>
    scope === "field" ? skippableFields(rule) : []
  const [path, setPath] = React.useState(firstPath)
  const [others, setOthers] = React.useState<string[]>([])
  const pathId = React.useId()
  const save = useSkipRules()
  const isPro = useTakoPro().data?.status?.pro
  const services = usePlatformData().services.filter(
    (s) => isPro && !s.databaseType && s.id !== serviceId
  )

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    save.mutate(
      {
        serviceIds: [serviceId, ...others],
        path: path.trim(),
        rules: rules
          .filter(({ name }) => chosen.includes(name))
          .flatMap((rule) => {
            const fields = fieldsOf(rule)
            return fields.length > 0
              ? fields.map((field) => ({ rule: rule.name, field }))
              : [{ rule: rule.name }]
          }),
      },
      {
        onSuccess: () => {
          onSaved?.()
          onClose()
        },
      }
    )
  }

  const toggle = (list: string[], id: string, on: boolean) =>
    on ? [...list, id] : list.filter((other) => other !== id)

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldSlashIcon className="size-4 shrink-0 text-primary" />
              Skip a rule
            </DialogTitle>
            <DialogDescription className="text-xs">
              For honest requests that Fugu takes for attacks. All other rules
              still apply.
            </DialogDescription>
          </DialogHeader>

          {hasFields ? (
            <Segmented
              label="Where to skip"
              options={[
                { id: "field", label: "Only where it matched" },
                { id: "path", label: "Whole path" },
              ]}
              value={scope}
              onChange={setScope}
              disabled={save.isPending}
              className="w-full max-sm:[&_button]:min-h-11"
            />
          ) : (
            rules.some((rule) => rule.variables.length > 0) && (
              <p className="text-xs text-muted-foreground">
                Fugu did not see a single field that matched, so the rule can
                only be skipped for the whole path.
              </p>
            )
          )}

          <fieldset disabled={save.isPending} className="space-y-1">
            <legend className="mb-1 text-sm font-medium text-foreground">
              {rules.length > 1 ? "Rules" : "Rule"}
            </legend>
            {rules.map((rule, index) => (
              <div
                key={rule.name}
                className="flex min-h-11 items-center gap-2 text-xs wrap-anywhere text-foreground sm:min-h-7"
              >
                <Checkbox
                  id={`${pathId}-rule-${index}`}
                  checked={chosen.includes(rule.name)}
                  onChange={(e) =>
                    setChosen(toggle(chosen, rule.name, e.target.checked))
                  }
                />
                <span className="min-w-0">
                  <AttackLabel label={describeRule(rule.name)} />{" "}
                  <label
                    htmlFor={`${pathId}-rule-${index}`}
                    className="cursor-pointer"
                  >
                    <span className="font-mono text-muted-foreground">
                      {rule.name}
                    </span>
                    {hasFields && (
                      <span className="block text-foreground">
                        {fieldsOf(rule).length > 0
                          ? `in ${fieldsOf(rule).join(", ")}`
                          : "on the whole path"}
                      </span>
                    )}
                  </label>
                </span>
              </div>
            ))}
          </fieldset>

          <Field>
            <FieldLabel htmlFor={pathId} className="text-xs">
              Path
            </FieldLabel>
            <Input
              id={pathId}
              value={path}
              onChange={(e) => setPath(e.target.value)}
              required
              disabled={save.isPending}
              spellCheck={false}
              autoCapitalize="none"
              aria-describedby={`${pathId}-hint`}
              className="font-mono"
            />
            <p id={`${pathId}-hint`} className="text-xs text-muted-foreground">
              End it with /* for everything below it, such as /notes/*.
            </p>
          </Field>

          {services.length > 0 && (
            <fieldset disabled={save.isPending} className="space-y-1">
              <legend className="mb-1 text-sm font-medium text-foreground">
                Also for
              </legend>
              <div className="max-h-40 overflow-y-auto">
                {services.map(({ id, name }) => (
                  <label
                    key={id}
                    className="flex min-h-11 cursor-pointer items-center gap-2 text-xs wrap-anywhere text-foreground sm:min-h-7"
                  >
                    <Checkbox
                      checked={others.includes(id)}
                      onChange={(e) =>
                        setOthers(toggle(others, id, e.target.checked))
                      }
                    />
                    <span className="min-w-0">{name}</span>
                  </label>
                ))}
              </div>
            </fieldset>
          )}

          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {save.error.message}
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
              disabled={chosen.length === 0 || !path.trim() || save.isPending}
            >
              {save.isPending
                ? "Saving..."
                : chosen.length > 1
                  ? "Skip rules"
                  : "Skip rule"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
