"use client"

import * as React from "react"
import {
  CheckIcon,
  FloppyDiskIcon,
  PushPinIcon,
  PushPinSlashIcon,
} from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { useUpdateServiceOps } from "@/hooks/use-services"
import type { ProjectService } from "@/types/platform"

const MAX_NOTES_CHARS = 4000

/**
 * Pin and operator note of a service. Both are stored on the server and shared by every user;
 * neither affects deploys, routing or status.
 */
export function ServiceOperatorNotes({ service }: { service: ProjectService }) {
  const saved = service.notes ?? ""
  // null means "no unsaved edit": the field then follows the server.
  const [draft, setDraft] = React.useState<string | null>(null)
  const notes = draft ?? saved
  const [error, setError] = React.useState<string | null>(null)
  const [justSaved, setJustSaved] = React.useState(false)
  const ops = useUpdateServiceOps()

  const run = (
    body: { pinned?: boolean; notes?: string },
    done?: () => void
  ) => {
    setError(null)
    ops.mutate(
      { id: service.id, ops: body },
      {
        onSuccess: () => {
          done?.()
        },
        onError: (e) =>
          setError(e instanceof Error ? e.message : "Could not save."),
      }
    )
  }

  const dirty = notes.trim() !== saved
  const pinned = !!service.pinned

  return (
    <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Pin and notes"
        description="A pinned service stays at the top of its lists. The note is for warnings other users should see before touching this service."
        action={
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="gap-1.5 text-xs"
            disabled={ops.isPending}
            onClick={() => run({ pinned: !pinned })}
          >
            {pinned ? (
              <PushPinSlashIcon className="size-3.5" />
            ) : (
              <PushPinIcon className="size-3.5" />
            )}
            {pinned ? "Unpin" : "Pin to top"}
          </Button>
        }
      />

      <Textarea
        value={notes}
        onChange={(e) => {
          setDraft(e.target.value)
          setJustSaved(false)
        }}
        maxLength={MAX_NOTES_CHARS}
        rows={4}
        placeholder="For example: binds legacy data, check env before redeploying"
        className="text-xs"
        aria-label="Service note"
      />

      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}

      <div className="flex items-center justify-between gap-3">
        <span className="text-xs text-muted-foreground">
          {notes.length}/{MAX_NOTES_CHARS}
        </span>
        <Button
          type="button"
          size="sm"
          className="gap-1.5 text-xs"
          disabled={!dirty || ops.isPending}
          onClick={() =>
            run({ notes: notes.trim() }, () => {
              setDraft(null)
              setJustSaved(true)
            })
          }
        >
          {justSaved && !dirty ? (
            <CheckIcon className="size-3.5" />
          ) : (
            <FloppyDiskIcon className="size-3.5" />
          )}
          {justSaved && !dirty ? "Saved" : "Save note"}
        </Button>
      </div>
    </div>
  )
}
