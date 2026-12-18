import type { CreateServiceForm } from "@/lib/create-service"
import type { FormErrors } from "@/hooks/use-zod-form"

export interface SectionProps {
  form: CreateServiceForm
  set: (patch: Partial<CreateServiceForm>) => void
  errors: FormErrors
  clearError: (field: string) => void
}

// Selection controls keep a 1px border and change its color; there is no
// second ring when selected.
export function choiceClass(selected: boolean): string {
  return selected
    ? "border-primary bg-primary/5 text-foreground"
    : "border-border bg-card text-muted-foreground hover:border-primary/40 hover:bg-muted/40"
}

// Replace one row of a list field without mutating it.
export function patchAt<T>(rows: T[], index: number, patch: Partial<T>): T[] {
  return rows.map((row, i) => (i === index ? { ...row, ...patch } : row))
}
