"use client"

import * as React from "react"
import Link from "next/link"
import { EnvelopeSimpleIcon, PlusIcon, TrashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { Segmented } from "@/components/ui/segmented"
import { useSaveReportMailings } from "@/hooks/use-tako-pro"
import type { ReportMailing, ReportMailings } from "@/services/tako-pro.service"

/** One row of the form. */
interface Row {
  key: number
  project: string
  every: ReportMailing["every"]
  to: string
  error?: string
}

const addresses = (text: string) => text.split(/[\s,;]+/).filter(Boolean)

/** Who gets which report by email. Only for an admin. */
export function ReportMailDialog({
  current: { mailings, hasMailServer },
  projects,
  onClose,
}: {
  current: ReportMailings
  projects: string[]
  onClose: () => void
}) {
  const save = useSaveReportMailings()
  const [rows, setRows] = React.useState<Row[]>(() =>
    mailings.length > 0
      ? mailings.map((it, key) => ({ ...it, key, to: it.to.join(", ") }))
      : [{ key: 0, project: "", every: "week", to: "" }]
  )
  const change = (key: number, part: Partial<Row>) =>
    setRows(rows.map((row) => (row.key === key ? { ...row, ...part } : row)))

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-lg">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(
              rows.map(({ project, every, to }) => ({
                project,
                every,
                to: addresses(to),
              })),
              { onSuccess: onClose }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <EnvelopeSimpleIcon className="size-4 shrink-0" />
              Email Reports
            </DialogTitle>
            <DialogDescription>
              The PDF goes out on Monday or on the first of the month, at 06:00
              UTC. Nobody sees the other addresses.
            </DialogDescription>
          </DialogHeader>

          {!hasMailServer && (
            <p className="border border-border bg-muted p-3 text-xs text-foreground">
              Nothing goes out without a mail server.{" "}
              <Link
                href="/settings#notifications"
                className="underline underline-offset-4"
              >
                Set one up
              </Link>
            </p>
          )}

          {rows.length > 0 && (
            <ul className="divide-y divide-border border-y border-border">
              {rows.map(({ key, project, every, to, error }, i) => (
                <li key={key} className="space-y-2 py-4">
                  <div className="flex gap-2 max-sm:flex-wrap">
                    <SearchableSelect
                      aria-label={`Project of report ${i + 1}`}
                      value={project}
                      onChange={(project) =>
                        change(key, { project, error: "" })
                      }
                      options={[
                        { value: "", label: "All projects" },
                        // A project that is gone stays readable.
                        ...[...new Set([...projects, project])]
                          .filter(Boolean)
                          .map((name) => ({ value: name, label: name })),
                      ]}
                      className="min-w-0 flex-1 max-sm:basis-full"
                    />
                    <Segmented
                      label={`How often report ${i + 1} goes out`}
                      options={[
                        { id: "week", label: "Week" },
                        { id: "month", label: "Month" },
                      ]}
                      value={every}
                      onChange={(every) => change(key, { every, error: "" })}
                      className="max-sm:flex-1"
                    />
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      title="Remove"
                      aria-label={`Remove report ${i + 1}`}
                      className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                      onClick={() =>
                        setRows(rows.filter((row) => row.key !== key))
                      }
                    >
                      <TrashIcon />
                    </Button>
                  </div>
                  <Input
                    aria-label={`Email addresses of report ${i + 1}`}
                    placeholder="ann@example.com, ben@example.com"
                    value={to}
                    required
                    onChange={(e) => change(key, { to: e.target.value })}
                  />
                  {error && (
                    <p className="text-xs wrap-anywhere text-destructive">
                      {error}
                    </p>
                  )}
                </li>
              ))}
            </ul>
          )}

          <Button
            type="button"
            size="sm"
            variant="outline"
            className="justify-self-start"
            onClick={() =>
              setRows([
                ...rows,
                {
                  key: Math.max(-1, ...rows.map((row) => row.key)) + 1,
                  project: "",
                  every: "week",
                  to: "",
                },
              ])
            }
          >
            <PlusIcon />
            Add Report
          </Button>

          {save.error && (
            <p role="alert" className="text-xs text-destructive">
              {save.error.message}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
