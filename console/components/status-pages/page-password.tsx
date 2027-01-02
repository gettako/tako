import * as React from "react"
import { EyeIcon, EyeSlashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"

/** The password that visitors enter. Nobody can read a stored one, only change or remove it. */
export function PagePassword({
  value,
  isStored,
  subscribers,
  onChange,
}: {
  /** Undefined keeps the stored one, and empty removes it. */
  value: string | undefined
  isStored: boolean
  subscribers: number
  onChange: (value: string | undefined) => void
}) {
  const [isShown, setShown] = React.useState(false)
  const id = React.useId()
  const keeps = isStored && value === undefined
  const tellsSubscribers = Boolean(value) && !isStored && subscribers > 0

  return (
    <Field className="sm:col-span-2">
      <FieldLabel htmlFor={id} className="text-xs">
        Password
      </FieldLabel>
      <div className="grid gap-2 sm:grid-cols-2 sm:gap-5">
        <div className="relative min-w-0">
          <Input
            id={id}
            type={isShown ? "text" : "password"}
            value={value ?? ""}
            maxLength={128}
            autoComplete="new-password"
            autoCapitalize="none"
            spellCheck={false}
            className="pr-11"
            placeholder={keeps ? "Unchanged" : "Anyone can open the page"}
            aria-describedby={tellsSubscribers ? `${id}-mail` : undefined}
            // An emptied field goes back to what is stored. Only the button removes it.
            onChange={(e) => onChange(e.target.value || undefined)}
          />
          <button
            type="button"
            aria-label={isShown ? "Hide Password" : "Show Password"}
            onClick={() => setShown((shown) => !shown)}
            className="absolute inset-y-0 right-0 flex w-11 items-center justify-center text-muted-foreground hover:text-foreground"
          >
            {isShown ? (
              <EyeSlashIcon className="size-4" />
            ) : (
              <EyeIcon className="size-4" />
            )}
          </button>
        </div>
        {keeps && (
          <Button
            type="button"
            variant="outline"
            className="justify-self-start max-sm:min-h-11"
            onClick={() => onChange("")}
          >
            Remove Password
          </Button>
        )}
      </div>
      {tellsSubscribers && (
        <p id={`${id}-mail`} className="text-xs text-muted-foreground">
          {subscribers === 1
            ? "1 subscriber keeps"
            : `${subscribers} subscribers keep`}{" "}
          getting emails about these services
        </p>
      )}
    </Field>
  )
}
