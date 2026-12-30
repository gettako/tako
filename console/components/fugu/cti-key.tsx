"use client"

import { FloppyDiskIcon } from "@phosphor-icons/react"
import * as React from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useFugu, useSetCtiKey } from "@/hooks/use-fugu"
import { failureMessage } from "@/lib/failure"

/** The operator's own key of the CrowdSec CTI. Only for an admin. */
export function CtiKey() {
  const { data } = useFugu()
  const save = useSetCtiKey()
  const [key, setKey] = React.useState("")
  if (!data) return null

  return (
    <form
      className="space-y-2 text-xs text-muted-foreground"
      onSubmit={(event) => {
        event.preventDefault()
        save.mutate(key.trim(), { onSuccess: () => setKey("") })
      }}
    >
      <label htmlFor="cti-key" className="text-foreground">
        CrowdSec CTI key
      </label>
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
            onClick={() => save.mutate("")}
          >
            Remove
          </Button>
        )}
      </div>
      <p id="cti-key-help">
        Adds what CrowdSec knows when you open an address, which is then sent to
        CrowdSec.{" "}
        <a
          href="https://docs.crowdsec.net/u/console/cti/cti_api_keys"
          target="_blank"
          rel="noopener noreferrer"
          className="underline underline-offset-4 hover:text-primary"
        >
          A free key
        </a>{" "}
        has 120 lookups a month.
      </p>
      {save.error && (
        <p role="alert" className="text-destructive">
          {failureMessage("save the key", save.error)}
        </p>
      )}
    </form>
  )
}
