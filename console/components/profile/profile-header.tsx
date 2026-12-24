"use client"

import * as React from "react"
import {
  CircleNotchIcon,
  ClockIcon,
  EnvelopeIcon,
  GlobeIcon,
  PencilSimpleIcon,
  ShieldCheckIcon,
} from "@phosphor-icons/react"

import { usePlatformData } from "@/context/platform-data-context"
import { confirmAction } from "@/lib/confirm"
import { UserAvatar } from "@/components/ui/user-avatar"
import { imageToAvatarBlob } from "@/lib/avatar"
import { cn } from "@/lib/utils"

export function ProfileHeader() {
  const { currentUser, setAvatar } = usePlatformData()
  const [avatarBusy, setAvatarBusy] = React.useState(false)
  const [avatarError, setAvatarError] = React.useState<string | null>(null)
  const fileRef = React.useRef<HTMLInputElement>(null)

  const changeAvatar = async (file: File | undefined) => {
    if (!file) return
    setAvatarBusy(true)
    setAvatarError(null)
    try {
      await setAvatar(await imageToAvatarBlob(file))
    } catch (error) {
      setAvatarError(
        error instanceof Error ? error.message : "Could not upload the image."
      )
    } finally {
      setAvatarBusy(false)
      if (fileRef.current) fileRef.current.value = ""
    }
  }

  const removeAvatar = async () => {
    const confirmed = await confirmAction({
      title: "Remove your profile image?",
      description: "Your initials are shown instead.",
      label: "Remove image",
      destructive: true,
    })
    if (!confirmed) return
    setAvatarBusy(true)
    setAvatarError(null)
    try {
      await setAvatar(null)
    } catch (error) {
      setAvatarError(
        error instanceof Error ? error.message : "Could not remove the image."
      )
    } finally {
      setAvatarBusy(false)
    }
  }

  return (
    <div className="tk-enter border border-border bg-card p-6">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center">
        {/* Avatar Block */}
        <div className="flex shrink-0 flex-col items-start gap-1.5">
          <button
            type="button"
            disabled={avatarBusy}
            onClick={() => fileRef.current?.click()}
            aria-label="Change profile image"
            className="group relative size-16 rounded-full border border-border outline-none focus-visible:border-ring"
          >
            <UserAvatar
              id={currentUser.id}
              name={currentUser.name}
              avatarUrl={currentUser.avatarUrl}
              fallback="OP"
              className="size-full text-xl"
            />
            <span
              className={cn(
                "absolute inset-0 flex items-center justify-center rounded-full bg-background/90 text-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 pointer-coarse:inset-auto pointer-coarse:right-0 pointer-coarse:bottom-0 pointer-coarse:size-5 pointer-coarse:opacity-100",
                avatarBusy && "opacity-100"
              )}
            >
              {avatarBusy ? (
                <CircleNotchIcon className="size-4 animate-spin pointer-coarse:size-3" />
              ) : (
                <PencilSimpleIcon className="size-4 pointer-coarse:size-3" />
              )}
            </span>
          </button>
          <input
            ref={fileRef}
            type="file"
            accept="image/png,image/jpeg,image/webp"
            className="hidden"
            aria-label="Choose a profile picture"
            onChange={(e) => void changeAvatar(e.target.files?.[0])}
          />
          {currentUser.avatarUrl && (
            <button
              type="button"
              disabled={avatarBusy}
              onClick={() => void removeAvatar()}
              className="text-xs text-muted-foreground hover:text-destructive hover:underline disabled:opacity-50"
            >
              Remove
            </button>
          )}
          {avatarError && (
            <p role="alert" className="max-w-40 text-xs text-destructive">
              {avatarError}
            </p>
          )}
        </div>

        {/* Profile Identity Details */}
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl leading-7 font-bold text-foreground">
              {currentUser.name}
            </h1>
            <span className="border border-border bg-muted px-2 py-0.5 font-mono text-xs font-semibold text-primary capitalize">
              {currentUser.role === "admin" ? "Admin" : "Member"}
            </span>
            {currentUser.twoFactorEnabled && (
              <span className="inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs font-medium text-emerald-500">
                <ShieldCheckIcon className="size-3" />
                <span>2FA on</span>
              </span>
            )}
          </div>

          <p className="font-mono text-xs text-muted-foreground">
            @{currentUser.handle}
          </p>

          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 font-mono text-xs text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <EnvelopeIcon className="size-3 text-primary" />
              <span>{currentUser.email}</span>
            </span>
            <span className="flex items-center gap-1.5">
              <GlobeIcon className="size-3 text-muted-foreground" />
              <span>{currentUser.timezone}</span>
            </span>
            <span className="flex items-center gap-1.5">
              <ClockIcon className="size-3 text-muted-foreground" />
              <span>Joined {currentUser.createdAt}</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  )
}
