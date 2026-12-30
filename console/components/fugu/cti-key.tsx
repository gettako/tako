"use client"

import { FloppyDiskIcon } from "@phosphor-icons/react"
import * as React from "react"

import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useFugu, useSetCtiKey } from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"

/** The operator's own key of the CrowdSec CTI. Only for an admin. */
export function CtiKey() {
  const { data } = useFugu()
  const save = useSetCtiKey()
  const [key, setKey] = React.useState("")
  if (!data) return null

  const handleRemove = async () => {
    const confirmed = await confirmAction({
      title: "Remove the CrowdSec CTI key?",
      description:
        "Addresses no longer show what CrowdSec knows. The key cannot be read back from Tako.",
      label: "Remove Key",
      destructive: true,
    })
    if (confirmed) save.mutate("")
  }

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        save.mutate(key.trim(), { onSuccess: () => setKey("") })
      }}
    >
      <Field>
        <FieldLabel htmlFor="cti-key" className="text-xs">
          CrowdSec CTI key
        </FieldLabel>
        <div className="flex gap-2">
          <Input
            id="cti-key"
            type="password"
            autoComplete="off"
            value={key}
            placeholder={data.ctiKey ? "••••••••••••" : undefined}
            onChange={(event) => setKey(event.target.value)}
            aria-describedby="cti-key-help"
            className="font-mono"
          />
          <Button
            type="submit"
            variant="outline"
            disabled={!key.trim() || save.isPending}
          >
            <FloppyDiskIcon />
            Save
          </Button>
          {data.ctiKey && (
            <Button
              type="button"
              variant="ghost"
              disabled={save.isPending}
              onClick={() => void handleRemove()}
            >
              Remove
            </Button>
          )}
        </div>
        <FieldDescription id="cti-key-help" className="text-xs">
          Adds what CrowdSec knows when you open an address, which is then sent
          to CrowdSec.{" "}
          <a
            href="https://docs.crowdsec.net/u/console/cti/cti_api_keys"
            target="_blank"
            rel="noopener noreferrer"
            className="underline underline-offset-4 hover:text-primary"
          >
            A free key
          </a>{" "}
          has 120 lookups a month.
        </FieldDescription>
        {save.error && (
          <p role="alert" className="text-xs text-destructive">
            {failureMessage("save the key", save.error)}
          </p>
        )}
      </Field>
    </form>
  )
}
