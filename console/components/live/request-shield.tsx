"use client"

import * as React from "react"
import {
  ShieldCheckIcon,
  ShieldIcon,
  ShieldWarningIcon,
} from "@phosphor-icons/react"

import { InspectEventDialog } from "@/components/fugu/inspect-event-dialog"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { useFuguEvent } from "@/hooks/use-fugu"
import type { HttpTrafficEvent } from "@/types/platform"

type Attack = NonNullable<HttpTrafficEvent["fugu"]>

const LOOKS = {
  blocked: {
    icon: ShieldCheckIcon,
    className: "text-destructive",
    text: "Attack, blocked by Fugu",
  },
  banned: {
    icon: ShieldCheckIcon,
    className: "text-destructive",
    text: "Banned address, blocked by Fugu",
  },
  passed: {
    icon: ShieldWarningIcon,
    className: "text-destructive",
    text: "Attack, passed in monitor mode",
  },
  unclear: {
    icon: ShieldIcon,
    className: "text-muted-foreground",
    text: "May be an attack: Fugu caught one of several equal requests",
  },
} as const

/** Marks a request that Fugu took for an attack, and opens what Fugu found. */
export function RequestShield({ attack }: { attack: Attack }) {
  const [open, setOpen] = React.useState(false)
  const { icon: Icon, className, text } = LOOKS[attack.result]
  return (
    <>
      <button
        type="button"
        title={text}
        aria-label={text}
        onClick={() => setOpen(true)}
        className={className}
      >
        <Icon weight="fill" className="size-3.5" />
      </button>
      {open && <Found id={attack.id} onClose={() => setOpen(false)} />}
    </>
  )
}

function Found({ id, onClose }: { id: string; onClose: () => void }) {
  const query = useFuguEvent(id)
  if (query.data) {
    return (
      <InspectEventDialog
        event={query.data}
        filters={{}}
        credit
        onClose={onClose}
      />
    )
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ShieldIcon className="size-4 shrink-0" />
            Request
          </DialogTitle>
        </DialogHeader>
        <p className="text-sm text-muted-foreground">
          {query.isError
            ? "Could not load what Fugu found."
            : query.isMissing
              ? "Tako has no details of this request."
              : "Loading..."}
        </p>
      </DialogContent>
    </Dialog>
  )
}
