"use client"

import * as React from "react"
import { useMutation } from "@tanstack/react-query"
import {
  CircleNotchIcon,
  LockIcon,
  PlusIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { setDomainAuth, type DomainAuthUser } from "@/services/services.service"

export function DomainAuthDialog({
  serviceId,
  domain,
  authUsers,
  onClose,
}: {
  serviceId: string
  domain: string
  authUsers: string[]
  onClose: () => void
}) {
  const { refreshServices } = usePlatformData()
  const [rows, setRows] = React.useState<(DomainAuthUser & { key: number })[]>(
    () =>
      (authUsers.length > 0 ? authUsers : [""]).map((username, key) => ({
        key,
        username,
        password: "",
      }))
  )
  const nextKey = React.useRef(rows.length)
  const save = useMutation({
    mutationFn: () =>
      setDomainAuth(
        serviceId,
        domain,
        rows.map(({ username, password }) => ({
          username: username.trim(),
          password,
        }))
      ),
    onSuccess: async () => {
      await refreshServices()
      onClose()
    },
  })
  const edit = (key: number, change: Partial<DomainAuthUser>) =>
    setRows((prev) =>
      prev.map((row) => (row.key === key ? { ...row, ...change } : row))
    )

  const wasProtected = authUsers.length > 0
  const opens = rows.length === 0

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <LockIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">Password protection</span>
            </DialogTitle>
            <DialogDescription className="font-mono break-all">
              {domain}
            </DialogDescription>
          </DialogHeader>

          <div className="-mx-1 max-h-[55vh] space-y-3 overflow-y-auto px-1 py-2">
            {rows.map((row, index) => {
              const stored = authUsers.includes(row.username.trim())
              return (
                <div key={row.key} className="flex items-center gap-2">
                  <Input
                    value={row.username}
                    onChange={(e) =>
                      edit(row.key, { username: e.target.value })
                    }
                    required
                    maxLength={64}
                    pattern="[A-Za-z0-9._@\-]+"
                    title="Letters, digits, or . _ @ -"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="Username"
                    aria-label={`Username ${index + 1}`}
                    className="min-w-0 flex-1 font-mono text-xs"
                  />
                  <Input
                    type="password"
                    value={row.password}
                    onChange={(e) =>
                      edit(row.key, { password: e.target.value })
                    }
                    required={!stored}
                    minLength={8}
                    maxLength={72}
                    autoComplete="new-password"
                    placeholder={stored ? "Keep password" : "Password"}
                    aria-label={`Password ${index + 1}`}
                    className="min-w-0 flex-1 text-xs"
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    onClick={() =>
                      setRows((prev) => prev.filter((r) => r.key !== row.key))
                    }
                    className="text-muted-foreground hover:text-destructive"
                    aria-label={`Remove user ${index + 1}`}
                  >
                    <TrashIcon className="size-3.5" />
                  </Button>
                </div>
              )
            })}
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1.5 text-xs"
              onClick={() => {
                const key = nextKey.current++
                setRows((prev) => [
                  ...prev,
                  { key, username: "", password: "" },
                ])
              }}
            >
              <PlusIcon className="size-3.5" />
              Add user
            </Button>
            {opens && wasProtected && (
              <p className="text-xs text-amber-700 dark:text-amber-400">
                Saving without users opens the domain to everyone.
              </p>
            )}
            {save.error && (
              <p role="alert" className="text-xs text-destructive">
                {save.error.message}
              </p>
            )}
          </div>

          <DialogFooter className="gap-2 sm:gap-3">
            <DialogClose
              render={
                <Button type="button" variant="outline" size="sm">
                  Cancel
                </Button>
              }
            />
            <Button
              type="submit"
              size="sm"
              disabled={save.isPending || (opens && !wasProtected)}
            >
              {save.isPending && (
                <CircleNotchIcon className="size-3.5 animate-spin" />
              )}
              {opens && wasProtected ? "Remove protection" : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
