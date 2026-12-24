"use client"

import * as React from "react"
import { CubeIcon, FileCodeIcon, PackageIcon } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ProjectService } from "@/types/platform"

const TYPE_ICONS = {
  [SERVICE_TYPE.DOCKERFILE]: { Icon: FileCodeIcon, color: "text-primary" },
  [SERVICE_TYPE.IMAGE]: { Icon: PackageIcon, color: "text-sky-500" },
  [SERVICE_TYPE.COMPOSE]: { Icon: CubeIcon, color: "text-emerald-500" },
}

/** The logo or favicon of a service, or the icon of its type. Always served by Tako. */
export function ServiceIcon({
  service,
  className,
}: {
  service: Pick<ProjectService, "type" | "icon">
  className?: string
}) {
  const [failedUrl, setFailedUrl] = React.useState<string | null>(null)
  const url = service.icon?.url

  if (url && failedUrl !== url) {
    return (
      // eslint-disable-next-line @next/next/no-img-element
      <img
        src={url}
        alt=""
        onError={() => setFailedUrl(url)}
        className={cn("shrink-0 object-contain", className)}
      />
    )
  }

  const { Icon, color } =
    TYPE_ICONS[service.type] ?? TYPE_ICONS[SERVICE_TYPE.COMPOSE]
  return <Icon className={cn("shrink-0", color, className)} />
}
