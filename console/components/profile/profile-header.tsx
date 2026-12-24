"use client"

import * as React from "react"
import {
  Camera,
  Check,
  Clock,
  Copy,
  Globe,
  Mail,
  ShieldCheck,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { confirmAction } from "@/lib/confirm"
import { copyToClipboard } from "@/lib/clipboard"
import { UserAvatar } from "@/components/ui/user-avatar"
import { imageToAvatarBlob } from "@/lib/avatar"

export function ProfileHeader() {
  const { currentUser, setAvatar } = usePlatformData()
  const [copiedId, setCopiedId] = React.useState(false)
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

  const handleCopyId = async () => {
    if (await copyToClipboard(currentUser.id)) {
      setCopiedId(true)
      setTimeout(() => setCopiedId(false), 2000)
    }
  }

  return (
    <div className="tk-enter border border-border bg-card p-6">
      <div className="flex flex-col gap-6 md:flex-row md:items-center md:justify-between">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-center">
          {/* Avatar Block */}
          <div className="flex shrink-0 flex-col items-start gap-1.5">
            <UserAvatar
              id={currentUser.id}
              name={currentUser.name}
              avatarUrl={currentUser.avatarUrl}
              fallback="OP"
              className="size-16 border border-border text-xl"
            />
            <input
              ref={fileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              aria-label="Choose a profile picture"
              onChange={(e) => void changeAvatar(e.target.files?.[0])}
            />
            <div className="flex items-center gap-2 text-xs">
              <button
                type="button"
                disabled={avatarBusy}
                onClick={() => fileRef.current?.click()}
                className="inline-flex items-center gap-1 text-primary hover:underline disabled:opacity-50"
              >
                <Camera className="size-3" />
                {avatarBusy ? "Saving..." : "Change"}
              </button>
              {currentUser.avatarUrl && (
                <button
                  type="button"
                  disabled={avatarBusy}
                  onClick={() => void removeAvatar()}
                  className="text-muted-foreground hover:text-destructive hover:underline disabled:opacity-50"
                >
                  Remove
                </button>
              )}
            </div>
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
              <span className="font-mono text-xs text-muted-foreground">
                @{currentUser.handle}
              </span>
              <span className="border border-border bg-muted px-2 py-0.5 font-mono text-xs font-semibold text-primary capitalize">
                {currentUser.role === "admin" ? "Admin" : "Member"}
              </span>
              {currentUser.twoFactorEnabled && (
                <span className="inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs font-medium text-emerald-500">
                  <ShieldCheck className="size-3" />
                  <span>2FA on</span>
                </span>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 font-mono text-xs text-muted-foreground">
              <span className="flex items-center gap-1.5">
                <Mail className="size-3 text-primary" />
                <span>{currentUser.email}</span>
              </span>
              <span className="flex items-center gap-1.5">
                <Globe className="size-3 text-muted-foreground" />
                <span>{currentUser.timezone}</span>
              </span>
              <span className="flex items-center gap-1.5">
                <Clock className="size-3 text-muted-foreground" />
                <span>Joined {currentUser.createdAt}</span>
              </span>
            </div>
          </div>
        </div>

        {/* Action Pills */}
        <div className="flex flex-wrap items-center gap-2 pt-2 md:pt-0">
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={handleCopyId}
            className="gap-1.5 font-mono text-xs"
            title={copiedId ? "Copied user ID" : "Copy user ID"}
            aria-label={
              copiedId ? "Copied user ID" : `Copy user ID (${currentUser.id})`
            }
          >
            {copiedId ? (
              <Check className="size-3 text-emerald-500" />
            ) : (
              <Copy className="size-3 text-muted-foreground" />
            )}
            <span>{copiedId ? "Copied" : currentUser.id}</span>
          </Button>
        </div>
      </div>
    </div>
  )
}
