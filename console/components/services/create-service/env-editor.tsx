import { Plus, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"

import { patchAt, type SectionProps } from "./shared"

export function EnvEditor({ form, set, errors, clearError }: SectionProps) {
  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <div>
          <FieldLabel className="text-xs font-semibold text-foreground">
            Environment Variables
          </FieldLabel>
          <p className="text-[11px] text-muted-foreground">
            Injected into the container process. Leave empty if the app needs
            none.
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            set({ envVars: [...form.envVars, { key: "", value: "" }] })
          }
          className="h-7 shrink-0 gap-1 px-2.5 text-xs font-medium"
        >
          <Plus className="size-3" />
          <span>Add Variable</span>
        </Button>
      </div>

      <div className="space-y-2">
        {form.envVars.map((row, index) => {
          const keyError = errors[`envVars.${index}.key`]
          return (
            <div key={index} className="space-y-1">
              <div className="flex items-center gap-2">
                <Input
                  placeholder="KEY_NAME"
                  value={row.key}
                  onChange={(e) => {
                    set({
                      envVars: patchAt(form.envVars, index, {
                        key: e.target.value,
                      }),
                    })
                    clearError(`envVars.${index}.key`)
                  }}
                  aria-invalid={Boolean(keyError)}
                  aria-describedby={
                    keyError ? `service-env-key-${index}-error` : undefined
                  }
                  className="h-8 min-w-0 flex-1 font-mono text-xs uppercase"
                />
                <span className="font-mono text-xs text-muted-foreground">
                  =
                </span>
                <Input
                  placeholder="Value"
                  value={row.value}
                  onChange={(e) =>
                    set({
                      envVars: patchAt(form.envVars, index, {
                        value: e.target.value,
                      }),
                    })
                  }
                  className="h-8 min-w-0 flex-1 font-mono text-xs"
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  onClick={() =>
                    set({ envVars: form.envVars.filter((_, i) => i !== index) })
                  }
                  className="size-8 shrink-0 text-muted-foreground hover:text-destructive"
                >
                  <Trash2 className="size-3.5" />
                  <span className="sr-only">Delete variable</span>
                </Button>
              </div>
              <FieldError
                id={`service-env-key-${index}-error`}
                className="text-[11px]"
              >
                {keyError}
              </FieldError>
            </div>
          )
        })}
      </div>
    </div>
  )
}
