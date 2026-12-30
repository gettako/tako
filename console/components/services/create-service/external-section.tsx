import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"

import type { SectionProps } from "./shared"

export function ExternalSection({
  form,
  set,
  errors,
  clearError,
}: SectionProps) {
  return (
    <section className="grid gap-4 sm:grid-cols-2">
      <Field data-invalid={Boolean(errors.upstream)}>
        <FieldLabel htmlFor="external-address" className="text-xs">
          Address
        </FieldLabel>
        <Input
          id="external-address"
          required
          autoComplete="off"
          placeholder="https://panel.example.com"
          value={form.upstream}
          onChange={(e) => {
            set({ upstream: e.target.value })
            clearError("upstream")
          }}
          aria-invalid={Boolean(errors.upstream)}
          aria-describedby={
            errors.upstream ? "external-address-error" : undefined
          }
          className="font-mono"
        />
        <FieldError id="external-address-error" className="text-xs">
          {errors.upstream}
        </FieldError>
      </Field>
      <Field>
        <FieldLabel htmlFor="external-domain" className="text-xs">
          Domain
        </FieldLabel>
        <Input
          id="external-domain"
          autoComplete="off"
          placeholder="panel.mydomain.com"
          value={form.domain}
          onChange={(e) => set({ domain: e.target.value })}
          className="font-mono"
        />
        <FieldDescription className="text-xs">
          Its DNS points to the node below.
        </FieldDescription>
      </Field>
    </section>
  )
}
