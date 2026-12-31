import { XIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Flag } from "@/components/ui/flag"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { COUNTRIES, listOf } from "@/lib/fugu-rules"

/** Takes one country after the other. The value has their codes, separated by commas. */
export function CountryPicker({
  id,
  value,
  onChange,
}: {
  id: string
  value: string
  onChange: (value: string) => void
}) {
  const codes = listOf(value)
  return (
    <div className="space-y-2">
      <SearchableSelect
        id={id}
        value=""
        placeholder="Add a country"
        onChange={(code) => onChange([...codes, code].join(","))}
        options={COUNTRIES.filter((c) => !codes.includes(c.value))}
      />
      {codes.length > 0 && (
        <ul className="flex flex-wrap gap-1.5">
          {COUNTRIES.filter((c) => codes.includes(c.value)).map(
            ({ value: code, label, flag }) => (
              <li
                key={code}
                className="flex items-center gap-1.5 border border-border bg-background pl-2 text-xs text-foreground"
              >
                {flag && <Flag src={flag} alt="" width={18} height={12} />}
                {label}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="text-muted-foreground hover:text-destructive max-sm:size-11"
                  title={`Remove ${label}`}
                  aria-label={`Remove ${label}`}
                  onClick={() =>
                    onChange(codes.filter((c) => c !== code).join(","))
                  }
                >
                  <XIcon />
                </Button>
              </li>
            )
          )}
        </ul>
      )}
    </div>
  )
}
