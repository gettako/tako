import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { formatMemory } from "@/lib/create-service"
import { cn } from "@/lib/utils"

import { choiceClass, type SectionProps } from "./shared"

const CPU_PRESETS = [0.25, 0.5, 1, 2, 4, 8]
const MEMORY_PRESETS = [256, 512, 1024, 2048, 4096, 8192]

function Presets({
  values,
  current,
  label,
  onPick,
}: {
  values: number[]
  current: number
  label: (value: number) => string
  onPick: (value: number) => void
}) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {values.map((value) => (
        <button
          key={value}
          type="button"
          aria-pressed={current === value}
          onClick={() => onPick(value)}
          className={cn(
            "rounded-md border px-2.5 py-1 font-mono text-xs transition-colors",
            choiceClass(current === value)
          )}
        >
          {label(value)}
        </button>
      ))}
    </div>
  )
}

export function ResourceFields({
  form,
  set,
  errors,
  clearError,
}: SectionProps) {
  return (
    <div className="space-y-5">
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <FieldLabel className="text-xs">CPU Limit</FieldLabel>
          <span className="font-mono text-xs font-medium text-foreground">
            {form.cpuLimit} vCPU ({Math.round(form.cpuLimit * 1000)}m)
          </span>
        </div>
        <Presets
          values={CPU_PRESETS}
          current={form.cpuLimit}
          label={(v) => `${v} vCPU`}
          onPick={(v) => {
            set({ cpuLimit: v })
            clearError("cpuLimit")
            clearError("cpuReservation")
          }}
        />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <Field data-invalid={Boolean(errors.cpuLimit)}>
            <FieldLabel className="text-[11px] text-muted-foreground">
              Custom CPU Limit
            </FieldLabel>
            <Input
              type="number"
              step="0.1"
              min="0.1"
              max="32"
              value={form.cpuLimit}
              onChange={(e) => {
                set({ cpuLimit: Number.parseFloat(e.target.value) || 0.5 })
                clearError("cpuLimit")
                clearError("cpuReservation")
              }}
              aria-label="Custom CPU limit"
              aria-invalid={Boolean(errors.cpuLimit)}
              aria-describedby={
                errors.cpuLimit ? "service-cpu-limit-error" : undefined
              }
              className="h-8 font-mono text-xs"
            />
            <FieldError id="service-cpu-limit-error" className="text-[11px]">
              {errors.cpuLimit}
            </FieldError>
          </Field>
          <Field data-invalid={Boolean(errors.cpuReservation)}>
            <FieldLabel className="text-[11px] text-muted-foreground">
              Guaranteed Reservation
            </FieldLabel>
            <Input
              type="number"
              step="0.05"
              min="0.05"
              max={form.cpuLimit}
              value={form.cpuReservation}
              onChange={(e) => {
                set({
                  cpuReservation: Number.parseFloat(e.target.value) || 0.1,
                })
                clearError("cpuReservation")
              }}
              aria-label="CPU reservation"
              aria-invalid={Boolean(errors.cpuReservation)}
              aria-describedby={
                errors.cpuReservation
                  ? "service-cpu-reservation-error"
                  : undefined
              }
              className="h-8 font-mono text-xs"
            />
            <FieldError
              id="service-cpu-reservation-error"
              className="text-[11px]"
            >
              {errors.cpuReservation}
            </FieldError>
          </Field>
        </div>
      </div>

      <div className="space-y-3 border-t border-border/60 pt-4">
        <div className="flex items-center justify-between">
          <FieldLabel className="text-xs">RAM Limit</FieldLabel>
          <span className="font-mono text-xs font-medium text-foreground">
            {formatMemory(form.memoryLimitMb)}
          </span>
        </div>
        <Presets
          values={MEMORY_PRESETS}
          current={form.memoryLimitMb}
          label={formatMemory}
          onPick={(v) => {
            set({ memoryLimitMb: v })
            clearError("memoryLimitMb")
            clearError("memoryReservationMb")
          }}
        />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <Field data-invalid={Boolean(errors.memoryLimitMb)}>
            <FieldLabel className="text-[11px] text-muted-foreground">
              Custom Memory Limit (MB)
            </FieldLabel>
            <Input
              type="number"
              step="64"
              min="64"
              max="65536"
              value={form.memoryLimitMb}
              onChange={(e) => {
                set({
                  memoryLimitMb: Number.parseInt(e.target.value, 10) || 512,
                })
                clearError("memoryLimitMb")
                clearError("memoryReservationMb")
              }}
              aria-label="Custom memory limit in MB"
              aria-invalid={Boolean(errors.memoryLimitMb)}
              aria-describedby={
                errors.memoryLimitMb ? "service-memory-limit-error" : undefined
              }
              className="h-8 font-mono text-xs"
            />
            <FieldError id="service-memory-limit-error" className="text-[11px]">
              {errors.memoryLimitMb}
            </FieldError>
          </Field>
          <Field data-invalid={Boolean(errors.memoryReservationMb)}>
            <FieldLabel className="text-[11px] text-muted-foreground">
              Memory Reservation (MB)
            </FieldLabel>
            <Input
              type="number"
              step="64"
              min="32"
              max={form.memoryLimitMb}
              value={form.memoryReservationMb}
              onChange={(e) => {
                set({
                  memoryReservationMb:
                    Number.parseInt(e.target.value, 10) || 128,
                })
                clearError("memoryReservationMb")
              }}
              aria-label="Memory reservation in MB"
              aria-invalid={Boolean(errors.memoryReservationMb)}
              aria-describedby={
                errors.memoryReservationMb
                  ? "service-memory-reservation-error"
                  : undefined
              }
              className="h-8 font-mono text-xs"
            />
            <FieldError
              id="service-memory-reservation-error"
              className="text-[11px]"
            >
              {errors.memoryReservationMb}
            </FieldError>
          </Field>
        </div>
      </div>
    </div>
  )
}
