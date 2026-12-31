"use client"

import { KeyIcon } from "@phosphor-icons/react"

import { Button, buttonVariants } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LICENSE_EMAIL, trialRequestUrl } from "@/lib/tako-pro"
import { cn } from "@/lib/utils"

/** Tako sends nothing itself: the person reads and sends the email. */
export function TakoProTrialDialog({
  installationId,
  onClose,
}: {
  installationId: string
  onClose: () => void
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyIcon className="size-4 shrink-0" />
            Tako Pro is not available to everyone yet
          </DialogTitle>
          <DialogDescription>
            Prices are to be announced. Until then you can ask for a trial
            license: all Pro features for 14 days, without support.
          </DialogDescription>
        </DialogHeader>

        <dl className="space-y-3 text-sm">
          <div className="space-y-1">
            <dt className="text-muted-foreground">Write to</dt>
            <dd className="wrap-anywhere text-foreground select-all">
              {LICENSE_EMAIL}
            </dd>
          </div>
          <div className="space-y-1">
            <dt className="text-muted-foreground">Installation ID</dt>
            <dd className="font-mono text-[13px] wrap-anywhere text-foreground select-all">
              {installationId}
            </dd>
          </div>
        </dl>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"

            className="max-sm:min-h-11"
            onClick={onClose}
          >
            Close
          </Button>
          <a
            href={trialRequestUrl(installationId)}
            className={cn(buttonVariants({ size: "sm" }), "max-sm:min-h-11")}
          >
            Request a Trial by Email
          </a>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
