import { Plus, Trash2 } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"
import type { RestartPolicy } from "@/lib/create-service"

import { patchAt, type SectionProps } from "./shared"
import { RESTART_POLICY_OPTIONS } from "./templates"

interface PortFieldsProps extends SectionProps {
  error: string | null
  onMappingChange: () => void
}

function numberField({
  id,
  label,
  value,
  error,
  onChange,
  min,
  max,
}: {
  id: string
  label: string
  value: string | number
  error?: string
  onChange: (value: string) => void
  min?: string
  max?: string
}) {
  return (
    <Field data-invalid={Boolean(error)}>
      <FieldLabel className="text-xs">{label}</FieldLabel>
      <Input
        type="number"
        min={min}
        max={max}
        placeholder="8080"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-label={label}
        aria-invalid={Boolean(error)}
        aria-describedby={error ? id : undefined}
        className="h-8 font-mono text-xs"
      />
      <FieldError id={id} className="text-[11px]">
        {error}
      </FieldError>
    </Field>
  )
}

export function PortFields({
  form,
  set,
  errors,
  clearError,
  error,
  onMappingChange,
}: PortFieldsProps) {
  const updateMapping = (
    index: number,
    patch: Partial<(typeof form.extraPortMappings)[number]>
  ) => {
    set({ extraPortMappings: patchAt(form.extraPortMappings, index, patch) })
    onMappingChange()
  }

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        {numberField({
          id: "service-host-port-error",
          label: "Host Port",
          value: form.hostPort,
          error: errors.hostPort,
          onChange: (v) => {
            set({ hostPort: v })
            clearError("hostPort")
          },
        })}
        {numberField({
          id: "service-container-port-error",
          label: "Container Port",
          value: form.containerPort,
          error: errors.containerPort,
          onChange: (v) => {
            set({ containerPort: v })
            clearError("containerPort")
          },
        })}
        {numberField({
          id: "service-replicas-error",
          label: "Replicas",
          value: form.replicas,
          min: "1",
          max: "16",
          error: errors.replicas,
          onChange: (v) => {
            set({ replicas: Number.parseInt(v, 10) || 1 })
            clearError("replicas")
          },
        })}
        <Field data-invalid={Boolean(errors.restartPolicy)}>
          <FieldLabel className="text-xs">Restart Policy</FieldLabel>
          <SearchableSelect
            value={form.restartPolicy}
            onChange={(val) => {
              set({ restartPolicy: val as RestartPolicy })
              clearError("restartPolicy")
            }}
            aria-label="Restart Policy"
            options={RESTART_POLICY_OPTIONS}
            placeholder="Select restart policy..."
            searchPlaceholder="Search restart policy..."
          />
          <FieldError id="service-restart-policy-error" className="text-[11px]">
            {errors.restartPolicy}
          </FieldError>
        </Field>
      </div>

      <label className="flex cursor-pointer items-start gap-2.5 text-xs">
        <input
          type="checkbox"
          checked={form.publishToHost}
          onChange={(e) => set({ publishToHost: e.target.checked })}
          className="mt-0.5 size-3.5 rounded border-border accent-primary"
        />
        <span className="leading-snug">
          <span className="block font-medium text-foreground">
            Publish port directly on host (0.0.0.0)
          </span>
          <span className="text-[11px] text-muted-foreground">
            Leave unchecked to keep traffic private to Traefik / localhost.
          </span>
        </span>
      </label>

      <div className="space-y-3 border-t border-border/60 pt-4">
        <div className="flex items-center justify-between gap-3">
          <div>
            <FieldLabel className="text-xs">
              Additional TCP / UDP Port Mappings
            </FieldLabel>
            <p className="text-[11px] text-muted-foreground">
              Expose extra ports (for example 53:53/udp) alongside HTTP routing.
            </p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              onMappingChange()
              set({
                extraPortMappings: [
                  ...form.extraPortMappings,
                  { host: 53, container: 53, protocol: "udp", hostIp: "" },
                ],
              })
            }}
            className="h-7 shrink-0 gap-1 px-2.5 text-xs font-medium"
          >
            <Plus className="size-3" />
            <span>Add Port Mapping</span>
          </Button>
        </div>

        {error && (
          <div
            role="alert"
            className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
          >
            {error}
          </div>
        )}

        {form.extraPortMappings.length > 0 && (
          <div className="space-y-2">
            {form.extraPortMappings.map((pm, idx) => (
              <div
                key={idx}
                className="grid grid-cols-2 gap-2 rounded-md border border-border bg-muted/20 p-2.5 sm:grid-cols-12 sm:items-center"
              >
                <Input
                  type="number"
                  placeholder="Host port"
                  aria-label={`Extra host port ${idx + 1}`}
                  value={pm.host || ""}
                  onChange={(e) =>
                    updateMapping(idx, {
                      host: Number.parseInt(e.target.value, 10) || 0,
                    })
                  }
                  className="h-8 font-mono text-xs sm:col-span-3"
                />
                <Input
                  type="number"
                  placeholder="Container port"
                  aria-label={`Extra container port ${idx + 1}`}
                  value={pm.container || ""}
                  onChange={(e) =>
                    updateMapping(idx, {
                      container: Number.parseInt(e.target.value, 10) || 0,
                    })
                  }
                  className="h-8 font-mono text-xs sm:col-span-3"
                />
                <select
                  aria-label={`Extra protocol ${idx + 1}`}
                  value={pm.protocol}
                  onChange={(e) =>
                    updateMapping(idx, {
                      protocol: e.target.value === "udp" ? "udp" : "tcp",
                    })
                  }
                  className="h-8 rounded-md border border-border bg-background px-2 font-mono text-xs uppercase sm:col-span-2"
                >
                  <option value="tcp">TCP</option>
                  <option value="udp">UDP</option>
                </select>
                <Input
                  placeholder="0.0.0.0 (optional)"
                  aria-label={`Extra host IP ${idx + 1}`}
                  value={pm.hostIp || ""}
                  onChange={(e) =>
                    updateMapping(idx, { hostIp: e.target.value })
                  }
                  className="h-8 font-mono text-xs sm:col-span-3"
                />
                <div className="flex justify-end sm:col-span-1">
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => {
                      set({
                        extraPortMappings: form.extraPortMappings.filter(
                          (_, i) => i !== idx
                        ),
                      })
                    }}
                    className="size-8 text-muted-foreground hover:text-destructive"
                  >
                    <Trash2 className="size-3.5" />
                    <span className="sr-only">Delete port mapping</span>
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
