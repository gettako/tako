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
import { usePlatformData } from "@/context/platform-data-context"
import { useSkipRules } from "@/hooks/use-fugu"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { describeRule } from "@/lib/fugu"

/**
 * Lets honest requests through, by switching rules off for a path. With Tako Pro it does so for
 * several services at once.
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
  rules: string[]
  onSaved?: () => void
  onClose: () => void
}) {
  const [chosen, setChosen] = React.useState(rules)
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
      { serviceIds: [serviceId, ...others], path: path.trim(), rules: chosen },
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
                className="flex min-h-11 cursor-pointer items-center gap-2 text-xs wrap-anywhere text-foreground sm:min-h-7"
              >
                <Checkbox
                  checked={chosen.includes(rule)}
                  onChange={(e) =>
                    setChosen(toggle(chosen, rule, e.target.checked))
                  }
                />
                <span className="min-w-0">
                  {describeRule(rule)}{" "}
                  <span className="font-mono text-muted-foreground">
                    {rule}
                  </span>
                </span>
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
