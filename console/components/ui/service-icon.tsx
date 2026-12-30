"use client"

import * as React from "react"
import {
  CubeIcon,
  FileCodeIcon,
  GlobeIcon,
  PackageIcon,
} from "@phosphor-icons/react"

import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ProjectService } from "@/types/platform"

const TYPE_ICONS = {
  [SERVICE_TYPE.DOCKERFILE]: FileCodeIcon,
  [SERVICE_TYPE.IMAGE]: PackageIcon,
  [SERVICE_TYPE.COMPOSE]: CubeIcon,
  [SERVICE_TYPE.EXTERNAL]: GlobeIcon,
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

  const Icon = TYPE_ICONS[service.type] ?? CubeIcon
  return <Icon className={cn("shrink-0 text-primary", className)} />
}
