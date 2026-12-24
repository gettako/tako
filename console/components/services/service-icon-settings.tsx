"use client"

import * as React from "react"
import { useMutation } from "@tanstack/react-query"
import {
  ArrowsClockwiseIcon,
  CircleNotchIcon,
  UploadSimpleIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { ServiceIcon } from "@/components/ui/service-icon"
import { usePlatformData } from "@/context/platform-data-context"
import {
  refreshServiceIcon,
  resetServiceIcon,
  uploadServiceIcon,
} from "@/services/services.service"
import { confirmAction } from "@/lib/confirm"
import type { ProjectService } from "@/types/platform"

const MAX_LOGO_BYTES = 1024 * 1024

export function ServiceIconSettings({ service }: { service: ProjectService }) {
  const { refreshServices } = usePlatformData()
  const fileRef = React.useRef<HTMLInputElement>(null)
  const change = useMutation({
    mutationFn: (run: () => Promise<void>) => run(),
    onSuccess: refreshServices,
  })
  const uploaded = service.icon?.uploaded

  const upload = (file: File | undefined) => {
    if (fileRef.current) fileRef.current.value = ""
    if (!file) return
    change.mutate(async () => {
      if (file.size > MAX_LOGO_BYTES)
        throw new Error("The logo must be at most 1 MB")
      await uploadServiceIcon(service.id, file)
    })
  }

  const removeLogo = async () => {
    const confirmed = await confirmAction({
      title: "Remove the uploaded logo?",
      description: "The favicon of the primary domain is used instead.",
      label: "Remove logo",
      destructive: true,
    })
    if (confirmed) change.mutate(() => resetServiceIcon(service.id))
  }

  return (
    <div className="tk-enter flex flex-wrap items-center gap-4 border border-border bg-card p-5 sm:p-6">
      <div className="flex size-12 shrink-0 items-center justify-center border border-border bg-muted/40">
        <ServiceIcon service={service} className="size-8" />
      </div>
      <div className="min-w-40 flex-1">
        <h2 className="text-sm font-semibold text-foreground">Icon</h2>
        <p className="text-xs text-muted-foreground">
          {uploaded
            ? "Uploaded logo"
            : service.icon
              ? "Favicon of the primary domain"
              : "No favicon found, showing the service type"}
        </p>
        {change.error && (
          <p role="alert" className="mt-1 text-xs text-destructive">
            {change.error.message}
          </p>
        )}
      </div>
      <input
        ref={fileRef}
        type="file"
        accept="image/png,image/jpeg,image/svg+xml"
        className="hidden"
        aria-label="Choose a logo"
        onChange={(e) => upload(e.target.files?.[0])}
      />
      <div className="flex flex-wrap items-center gap-2">
        {change.isPending && (
          <CircleNotchIcon className="size-3.5 animate-spin text-muted-foreground" />
        )}
        {uploaded ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="text-xs"
            disabled={change.isPending}
            onClick={() => void removeLogo()}
          >
            Use Favicon
          </Button>
        ) : (
          (service.domains?.length ?? 0) > 0 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1.5 text-xs"
              disabled={change.isPending}
              onClick={() =>
                change.mutate(() => refreshServiceIcon(service.id))
              }
            >
              <ArrowsClockwiseIcon className="size-3" />
              Refresh Favicon
            </Button>
          )
        )}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="gap-1.5 text-xs"
          disabled={change.isPending}
          onClick={() => fileRef.current?.click()}
        >
          <UploadSimpleIcon className="size-3" />
          Upload Logo
        </Button>
      </div>
    </div>
  )
}
