"use client"

import * as React from "react"

import { avatarHue } from "@/lib/avatar"
import { cn } from "@/lib/utils"
import { getInitials } from "@/lib/user"

interface UserAvatarProps {
  id?: string
  name?: string
  avatarUrl?: string
  fallback?: string
  className?: string
}

/** The uploaded picture, or initials on a colour taken from the user id. No third-party images. */
export function UserAvatar({
  id,
  name,
  avatarUrl,
  fallback = "?",
  className,
}: UserAvatarProps) {
  const [failedUrl, setFailedUrl] = React.useState<string | null>(null)
  const showImage = Boolean(avatarUrl) && failedUrl !== avatarUrl

  if (showImage) {
    return (
      // eslint-disable-next-line @next/next/no-img-element
      <img
        src={avatarUrl}
        alt=""
        referrerPolicy="no-referrer"
        onError={() => setFailedUrl(avatarUrl ?? null)}
        className={cn("shrink-0 rounded-full object-cover", className)}
      />
    )
  }

  const hue = avatarHue(id || name || "")
  return (
    <span
      aria-hidden="true"
      style={{
        backgroundColor: `color-mix(in oklab, hsl(${hue} 55% 50%) 22%, transparent)`,
      }}
      className={cn(
        "flex shrink-0 items-center justify-center rounded-full font-mono font-semibold text-foreground",
        className
      )}
    >
      {getInitials(name, fallback)}
    </span>
  )
}
