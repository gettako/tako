import { Plus, Trash2 } from "lucide-react"

import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import { FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"

import { patchAt, type SectionProps } from "./shared"

interface VolumesEditorProps extends Pick<SectionProps, "form" | "set"> {
  error: string | null
  onChange: () => void
}

export function VolumesEditor({
  form,
  set,
  error,
  onChange,
}: VolumesEditorProps) {
  const update = (
    index: number,
    patch: Partial<(typeof form.volumes)[number]>
  ) => {
    set({ volumes: patchAt(form.volumes, index, patch) })
    onChange()
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <div>
          <FieldLabel className="text-xs font-semibold text-foreground">
            Persistent Volumes & Bind Mounts
          </FieldLabel>
          <p className="text-xs text-muted-foreground">
            Named Docker volumes or host bind mounts that survive redeploys.
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            onChange()
            set({
              volumes: [
                ...form.volumes,
                { type: "volume", source: "", target: "", readOnly: false },
              ],
            })
          }}
          className="h-7 shrink-0 gap-1 px-2.5 text-xs font-medium"
        >
          <Plus className="size-3" />
          <span>Add Volume</span>
        </Button>
      </div>

      {error && (
        <div
          role="alert"
          className="border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
        >
          {error}
        </div>
      )}

      {form.volumes.length > 0 && (
        <div className="space-y-2">
          {form.volumes.map((vol, index) => (
            <div
              key={index}
              className="grid grid-cols-1 gap-2 border border-border bg-muted/20 p-2.5 sm:grid-cols-12 sm:items-center"
            >
              <SearchableSelect
                aria-label={`Volume type ${index + 1}`}
                options={[
                  { value: "volume", label: "volume" },
                  { value: "bind", label: "bind" },
                ]}
                value={vol.type}
                onChange={(value) =>
                  update(index, { type: value === "bind" ? "bind" : "volume" })
                }
                className="sm:col-span-3"
                triggerClassName="h-8 px-2 font-mono"
              />
              <Input
                placeholder={vol.type === "bind" ? "/host/path" : "vault_data"}
                aria-label={`Volume source ${index + 1}`}
                value={vol.source}
                onChange={(e) => update(index, { source: e.target.value })}
                className="h-8 font-mono text-xs sm:col-span-3"
              />
              <Input
                placeholder="/data"
                aria-label={`Volume target ${index + 1}`}
                value={vol.target}
                onChange={(e) => update(index, { target: e.target.value })}
                className="h-8 font-mono text-xs sm:col-span-3"
              />
              <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground sm:col-span-2">
                <Checkbox
                  checked={vol.readOnly}
                  onChange={(e) =>
                    update(index, { readOnly: e.target.checked })
                  }
                />
                <span>Read-only</span>
              </label>
              <div className="flex justify-end sm:col-span-1">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  onClick={() =>
                    set({ volumes: form.volumes.filter((_, i) => i !== index) })
                  }
                  className="size-8 text-muted-foreground hover:text-destructive"
                >
                  <Trash2 className="size-3.5" />
                  <span className="sr-only">Delete volume</span>
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
