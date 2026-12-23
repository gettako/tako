import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import type { ClusterNode } from "@/types/platform"

import { NodePicker } from "./node-picker"
import type { SectionProps } from "./shared"

interface ServiceSectionProps extends SectionProps {
  nodes: ClusterNode[]
}

export function ServiceSection({ nodes, ...section }: ServiceSectionProps) {
  const { form, set, errors, clearError } = section
  return (
    <section className="space-y-4" aria-labelledby="create-service-identity">
      <h3
        id="create-service-identity"
        className="text-sm font-semibold text-foreground"
      >
        Service
      </h3>

      <Field data-invalid={Boolean(errors.name)}>
        <FieldLabel className="text-xs">Service Name</FieldLabel>
        <Input
          required
          placeholder="e.g. auth-gateway"
          value={form.name}
          onChange={(e) => {
            set({ name: e.target.value })
            clearError("name")
          }}
          aria-invalid={Boolean(errors.name)}
          aria-describedby={errors.name ? "service-name-error" : undefined}
          className="text-xs font-medium"
        />
        <FieldError id="service-name-error" className="text-xs">
          {errors.name}
        </FieldError>
      </Field>

      <NodePicker {...section} nodes={nodes} />
    </section>
  )
}
