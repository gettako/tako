import { ChevronDown } from "lucide-react"

import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { advancedSummary } from "@/lib/create-service"
import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

import { EnvEditor } from "./env-editor"
import { NodePicker } from "./node-picker"
import { PortFields } from "./port-fields"
import { ResourceFields } from "./resource-fields"
import type { SectionProps } from "./shared"
import { VolumesEditor } from "./volumes-editor"

interface AdvancedSectionProps extends SectionProps {
  nodes: ClusterNode[]
  open: boolean
  onToggle: () => void
  portMappingError: string | null
  volumeError: string | null
  onPortMappingChange: () => void
  onVolumeChange: () => void
}

export function AdvancedSection({
  open,
  onToggle,
  nodes,
  portMappingError,
  volumeError,
  onPortMappingChange,
  onVolumeChange,
  ...section
}: AdvancedSectionProps) {
  const { form, set, errors, clearError } = section

  return (
    <section className="border-t border-border pt-4">
      <button
        type="button"
        aria-expanded={open}
        aria-controls="create-service-advanced"
        onClick={onToggle}
        className="flex w-full items-center justify-between gap-3 rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
      >
        <span className="min-w-0">
          <span className="block text-xs font-semibold text-foreground">
            Advanced
          </span>
          <span className="block truncate font-mono text-[11px] text-muted-foreground">
            {advancedSummary(form)}
          </span>
        </span>
        <ChevronDown
          className={cn(
            "size-4 shrink-0 text-muted-foreground transition-transform",
            open && "rotate-180"
          )}
        />
      </button>

      {open && (
        <div id="create-service-advanced" className="mt-5 space-y-6">
          <NodePicker {...section} nodes={nodes} />

          <ResourceFields {...section} />

          <div className="border-t border-border/60 pt-4">
            <PortFields
              {...section}
              error={portMappingError}
              onMappingChange={onPortMappingChange}
            />
          </div>

          <div className="border-t border-border/60 pt-4">
            <VolumesEditor
              form={form}
              set={set}
              error={volumeError}
              onChange={onVolumeChange}
            />
          </div>

          <div className="border-t border-border/60 pt-4">
            <EnvEditor {...section} />
          </div>

          <Field data-invalid={Boolean(errors.description)}>
            <FieldLabel className="text-xs">Description (optional)</FieldLabel>
            <Input
              placeholder="Brief workload summary for team telemetry..."
              value={form.description}
              onChange={(e) => {
                set({ description: e.target.value })
                clearError("description")
              }}
              aria-invalid={Boolean(errors.description)}
              aria-describedby={
                errors.description ? "service-description-error" : undefined
              }
              className="text-xs"
            />
            <FieldError id="service-description-error" className="text-[11px]">
              {errors.description}
            </FieldError>
          </Field>
        </div>
      )}
    </section>
  )
}
