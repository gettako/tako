"use client"

import * as React from "react"
import { FloppyDiskIcon, PlusIcon } from "@phosphor-icons/react"

import { BanList, useGoingOn } from "@/components/fugu/ban-list"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { LoadError } from "@/components/ui/load-error"
import { Textarea } from "@/components/ui/textarea"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useFuguSharing,
  useLiftSharedFuguBan,
  useSaveFuguSharing,
} from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { isAdminRole } from "@/lib/roles"
import type { FuguSharing } from "@/services/fugu.service"

/** Part of Tako Pro: a ban on two services counts for all (#723). */
export function SharedBansPanel() {
  const { currentUser } = usePlatformData()
  const canEdit = isAdminRole(currentUser.role)
  const query = useFuguSharing()
  const save = useSaveFuguSharing()
  const lift = useLiftSharedFuguBan()
  const bans = useGoingOn(query.data?.bans ?? [])

  const handleTurnOff = async (except: string[]) => {
    const confirmed = await confirmAction({
      title: "Turn Shared Bans off?",
      description:
        "Shared bans end now. Each service keeps the bans that began there.",
      label: "Turn Off",
      destructive: true,
    })
    if (confirmed) save.mutate({ enabled: false, except })
  }

  return (
    <section
      aria-label="Shared Bans"
      className="tk-enter min-w-0 space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Shared Bans"
        description="When Fugu bans an address on two services at the same time, all services that ban addresses refuse it, on every node."
        action={
          canEdit &&
          query.data?.enabled && (
            <Button
              type="button"
              variant="outline"
              disabled={save.isPending}
              onClick={() => void handleTurnOff(query.data.except)}
            >
              Turn Off
            </Button>
          )
        }
      />
      <LoadError what="the shared bans" query={query} />
      {query.isPending && (
        <p className="text-xs text-muted-foreground">Loading...</p>
      )}
      {query.data && canEdit && (
        <Exceptions
          // A change of the state starts with what is saved.
          key={String(query.data.enabled)}
          saved={query.data}
          save={save}
        />
      )}
      {query.data?.enabled &&
        (bans.length > 0 ? (
          <div className="-mx-5 -mb-5 border-t border-border sm:-mx-6 sm:-mb-6">
            <BanList bans={bans} lift={canEdit ? lift : undefined} />
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">
            No address is banned everywhere now.
          </p>
        ))}
      {query.data && !query.data.enabled && !canEdit && (
        <p className="text-xs text-muted-foreground">Off</p>
      )}
    </section>
  )
}

/** The server writes one address as a network. */
const shown = (network: string) =>
  network.replace(network.includes(":") ? /\/128$/ : /\/32$/, "")

function Exceptions({
  saved: { enabled, except, yourAddress },
  save,
}: {
  saved: FuguSharing
  save: ReturnType<typeof useSaveFuguSharing>
}) {
  const kept = except.map(shown).join("\n")
  // Nobody should lock themselves out of every site with the first click.
  const start = enabled || kept ? kept : (yourAddress ?? "")
  const [text, setText] = React.useState<string>()
  const value = text ?? start
  const lines = value.split(/[\s,]+/).filter(Boolean)
  const isDirty = lines.join("\n") !== kept

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        save.mutate(
          { enabled: true, except: lines },
          { onSuccess: () => setText(undefined) }
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor="never-share" className="text-xs">
          Never share bans of
        </FieldLabel>
        <Textarea
          id="never-share"
          value={value}
          onChange={(event) => setText(event.target.value)}
          placeholder="203.0.113.0/24"
          spellCheck={false}
          aria-describedby="never-share-help"
          className="max-w-lg font-mono"
        />
        <FieldDescription id="never-share-help" className="text-xs">
          One address or network per line, such as your office.
        </FieldDescription>
        {save.error && (
          <p role="alert" className="text-xs text-destructive">
            {failureMessage("change the shared bans", save.error)}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button
            type="submit"
            variant={enabled ? "outline" : "default"}
            className="max-sm:min-h-11"
            disabled={save.isPending || (enabled && !isDirty)}
          >
            {enabled && <FloppyDiskIcon />}
            {enabled ? "Save" : "Turn On"}
          </Button>
          {yourAddress && !lines.includes(yourAddress) && (
            <Button
              type="button"
              variant="ghost"
              className="max-sm:min-h-11"
              onClick={() => setText([...lines, yourAddress].join("\n"))}
            >
              <PlusIcon />
              Add My Address
            </Button>
          )}
        </div>
      </Field>
    </form>
  )
}
