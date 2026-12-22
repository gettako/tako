import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { slugify } from "@/lib/create-service"
import { NO_INGRESS_REASON } from "@/lib/ingress"

import type { SectionProps } from "./shared"

interface ServiceSectionProps extends SectionProps {
  noIngress: boolean
}

export function ServiceSection({
  form,
  set,
  errors,
  clearError,
  noIngress,
}: ServiceSectionProps) {
  return (
    <section className="space-y-4" aria-labelledby="create-service-identity">
      <h3
        id="create-service-identity"
        className="text-sm font-semibold text-foreground"
      >
        Service
      </h3>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Field data-invalid={Boolean(errors.name)}>
          <FieldLabel className="text-xs">Service Name</FieldLabel>
          <Input
            required
            placeholder="e.g. auth-gateway"
            value={form.name}
            onChange={(e) => {
              set({ name: e.target.value, slug: slugify(e.target.value) })
              clearError("name")
              clearError("slug")
            }}
            aria-invalid={Boolean(errors.name)}
            aria-describedby={errors.name ? "service-name-error" : undefined}
            className="text-xs font-medium"
          />
          <FieldError id="service-name-error" className="text-xs">
            {errors.name}
          </FieldError>
        </Field>

        <Field data-invalid={Boolean(errors.slug)}>
          <FieldLabel className="text-xs">Identifier / Slug</FieldLabel>
          <Input
            required
            placeholder="auth-gateway"
            value={form.slug}
            onChange={(e) => {
              set({ slug: e.target.value })
              clearError("slug")
            }}
            aria-invalid={Boolean(errors.slug)}
            aria-describedby={errors.slug ? "service-slug-error" : undefined}
            className="font-mono text-xs"
          />
          <FieldError id="service-slug-error" className="text-xs">
            {errors.slug}
          </FieldError>
        </Field>
      </div>

      <Field>
        <FieldLabel className="text-xs">
          Domains (optional, comma-separated)
        </FieldLabel>
        <Input
          placeholder="app.example.com, vault.example.com"
          value={noIngress ? "" : form.domainsInput}
          onChange={(e) => set({ domainsInput: e.target.value })}
          disabled={noIngress}
          className="font-mono text-xs"
        />
        <span className="text-xs text-muted-foreground">
          {noIngress
            ? NO_INGRESS_REASON
            : "Point the domain to the node; the HTTPS certificate is issued automatically."}
        </span>
      </Field>
    </section>
  )
}
