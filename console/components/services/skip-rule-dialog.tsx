"use client"

import * as React from "react"
import { ShieldSlashIcon } from "@phosphor-icons/react"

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
import { Label } from "@/components/ui/label"
import { useSaveServiceFugu } from "@/hooks/use-fugu"
import { activeRules, fuguSettings, isExcluded } from "@/lib/fugu"
import type { FuguEvent, ServiceFugu } from "@/services/fugu.service"

/** Lets the requests of an event through, by switching its rules off for a path. */
export function SkipRuleDialog({
  serviceId,
  saved,
  event,
  onClose,
}: {
  serviceId: string
  saved: ServiceFugu
  event: FuguEvent
  onClose: () => void
}) {
  const [rules] = React.useState(() => activeRules(event, saved.exclusions))
  const [chosen, setChosen] = React.useState(rules)
  const [path, setPath] = React.useState(event.path)
  const pathId = React.useId()
  const save = useSaveServiceFugu(serviceId)

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const target = path.trim()
    const added = chosen
      .filter((rule) => !isExcluded(saved.exclusions, target, rule))
      .map((rule) => ({ path: target, rule }))
    save.mutate(
      {
        ...fuguSettings(saved),
        exclusions: [...saved.exclusions, ...added],
      },
      { onSuccess: onClose }
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-md">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldSlashIcon className="size-4 shrink-0 text-primary" />
              Skip a rule
            </DialogTitle>
            <DialogDescription className="text-xs">
              For honest requests that Fugu takes for attacks. All other rules
              still apply to this path.
            </DialogDescription>
          </DialogHeader>

          <fieldset disabled={save.isPending} className="space-y-1">
            <legend className="mb-1 text-sm font-medium text-foreground">
              {rules.length > 1 ? "Rules" : "Rule"}
            </legend>
            {rules.map((rule) => (
              <label
                key={rule}
                className="flex min-h-11 cursor-pointer items-center gap-2 font-mono text-xs wrap-anywhere text-foreground sm:min-h-7"
              >
                <Checkbox
                  checked={chosen.includes(rule)}
                  onChange={(e) =>
                    setChosen(
                      e.target.checked
                        ? [...chosen, rule]
                        : chosen.filter((name) => name !== rule)
                    )
                  }
                />
                <span className="min-w-0">{rule}</span>
              </label>
            ))}
          </fieldset>

          <div className="space-y-2">
            <Label htmlFor={pathId}>Path</Label>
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
          </div>

          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {save.error.message}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              size="sm"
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
