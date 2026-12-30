"use client"

import { GearIcon } from "@phosphor-icons/react"

import { CtiKey } from "@/components/fugu/cti-key"
import { FuguRetention } from "@/components/fugu/fugu-retention"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"

/** What applies to Fugu on all services. Only for an admin. */
export function FuguSettingsDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GearIcon className="size-4 shrink-0" />
            Fugu settings
          </DialogTitle>
        </DialogHeader>
        <FuguRetention />
        <CtiKey />
      </DialogContent>
    </Dialog>
  )
}
