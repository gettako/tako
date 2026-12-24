"use client"

import { useMutation } from "@tanstack/react-query"
import { CircleNotchIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { formatRelativeTime } from "@/lib/adapters"
import { cn } from "@/lib/utils"
import { checkServiceImage } from "@/services/services.service"
import type { ProjectService } from "@/types/platform"

/** The configured image of a service and whether the registry has a newer one under its tag. */
export function ServiceImageCheck({ service }: { service: ProjectService }) {
  const { refreshServices } = usePlatformData()
  const checkImage = useMutation({
    mutationFn: checkServiceImage,
    onSuccess: refreshServices,
  })
  const check = service.imageCheck
  const requestError = checkImage.error?.message

  let result: string | null = null
  if (requestError) result = `Check failed: ${requestError}`
  else if (check) {
    const outcome = check.error
      ? `Check failed: ${check.error}`
      : check.updateAvailable
        ? "Update available, deploy to install it"
        : "Up to date"
    result = `${outcome}, checked ${formatRelativeTime(check.checkedAt).toLowerCase()}`
  }

  return (
    <div className="min-w-0 px-4 py-3">
      <dt className="text-muted-foreground">Image</dt>
      <dd className="mt-1 font-mono font-medium break-all text-foreground">
        {service.image}
      </dd>
      <dd className="mt-2 space-y-1.5">
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="text-xs"
          disabled={checkImage.isPending}
          onClick={() => checkImage.mutate(service.id)}
        >
          {checkImage.isPending && (
            <CircleNotchIcon className="size-3.5 animate-spin" />
          )}
          Check for update
        </Button>
        {result && !checkImage.isPending && (
          <output
            className={cn(
              "block break-words",
              requestError || check?.error
                ? "text-destructive"
                : check?.updateAvailable
                  ? "text-amber-700 dark:text-amber-400"
                  : "text-muted-foreground"
            )}
          >
            {result}
          </output>
        )}
      </dd>
    </div>
  )
}
