"use client"

import * as React from "react"
import { PlusIcon, ShareNetworkIcon, TrashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { useSaveFuguSharing } from "@/hooks/use-fugu"
import { failureMessage } from "@/lib/failure"
import type { FuguSharing } from "@/services/fugu.service"

/** The server writes one address as a network. */
const shown = (network: string) =>
  network.replace(network.includes(":") ? /\/128$/ : /\/32$/, "")

const withAdded = (addresses: string[], text: string) => [
  ...new Set([...addresses, ...text.split(/[\s,]+/).filter(Boolean)]),
]

/** Which addresses are never shared. It also comes before shared bans are turned on. */
export function NeverSharedDialog({
  saved: { enabled, except, yourAddress },
  onClose,
}: {
  saved: FuguSharing
  onClose: () => void
}) {
  const save = useSaveFuguSharing()
  const [addresses, setAddresses] = React.useState(() =>
    // Nobody should lock themselves out of every site with the first click.
    !enabled && except.length === 0 && yourAddress
      ? [yourAddress]
      : except.map(shown)
  )
  const [text, setText] = React.useState("")
  const add = (more: string) => {
    setAddresses(withAdded(addresses, more))
    setText("")
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-md">
        <form
          className="contents"
          onSubmit={(event) => {
            event.preventDefault()
            save.mutate(
              // What is typed and not added yet counts too.
              { enabled: true, except: withAdded(addresses, text) },
              { onSuccess: onClose }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShareNetworkIcon className="size-4 shrink-0" />
              {enabled ? "Never Shared" : "Turn On Shared Bans"}
            </DialogTitle>
            <DialogDescription>
              Add the addresses you work from. Otherwise a false alarm on two
              services can lock you out of all of them.
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-2">
            <label
              htmlFor="never-share"
              className="text-xs font-medium text-foreground"
            >
              Address or network
            </label>
            <div className="flex gap-2">
              <Input
                id="never-share"
                value={text}
                onChange={(event) => setText(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && text.trim()) {
                    event.preventDefault()
                    add(text)
                  }
                }}
                placeholder="203.0.113.0/24"
                spellCheck={false}
                autoComplete="off"
                className="min-w-0 flex-1 font-mono"
              />
              <Button
                type="button"
                variant="outline"
                disabled={!text.trim()}
                onClick={() => add(text)}
              >
                Add
              </Button>
            </div>
          </div>

          {addresses.length > 0 && (
            <ul
              aria-label="Never shared"
              className="max-h-60 divide-y divide-border overflow-y-auto border-y border-border"
            >
              {addresses.map((address) => (
                <li
                  key={address}
                  className="flex items-center gap-3 py-1.5 text-xs"
                >
                  <span className="min-w-0 flex-1 wrap-anywhere">
                    <span className="font-mono text-foreground">{address}</span>
                    {address === yourAddress && (
                      <span className="ml-2 text-muted-foreground">
                        Your address
                      </span>
                    )}
                  </span>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    title="Remove"
                    aria-label={`Remove ${address}`}
                    className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                    onClick={() =>
                      setAddresses(addresses.filter((it) => it !== address))
                    }
                  >
                    <TrashIcon />
                  </Button>
                </li>
              ))}
            </ul>
          )}

          {yourAddress && !addresses.includes(yourAddress) && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="justify-self-start"
              onClick={() => setAddresses(withAdded(addresses, yourAddress))}
            >
              <PlusIcon />
              Add My Address
            </Button>
          )}

          {save.error && (
            <p role="alert" className="text-xs text-destructive">
              {failureMessage("save the addresses", save.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {enabled ? "Save" : "Turn On"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
