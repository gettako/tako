"use client"

import * as React from "react"
import { ChartBarIcon, DownloadSimpleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { Segmented } from "@/components/ui/segmented"
import { useFuguReport, useFuguReports } from "@/hooks/use-fugu-pro"
import { describePeriod } from "@/lib/fugu-pro"
import { cn } from "@/lib/utils"
import { fuguReportUrl, type FuguReport } from "@/services/fugu-pro.service"

const number = (n: number) => n.toLocaleString("en-US")

export function FuguReportsTab() {
  const list = useFuguReports()
  const [kind, setKind] = React.useState<"weeks" | "months">("weeks")
  const [chosen, setChosen] = React.useState("")
  const [project, setProject] = React.useState("all")

  const periods = list.data?.[kind] ?? []
  const period = periods.find((p) => p.id === chosen) ?? periods[0]
  const only = project === "all" ? "" : project
  const report = useFuguReport(period?.id, only)

  if (!list.data) {
    return list.error ? (
      <LoadError what="the reports" query={list} />
    ) : (
      <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
        Loading...
      </p>
    )
  }
  if (!period) {
    return (
      <EmptyState
        icon={ChartBarIcon}
        title="No reports yet"
        description="The first one appears with the first request that Fugu catches."
      />
    )
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          label="Length of the report"
          options={[
            { id: "weeks", label: "Week" },
            { id: "months", label: "Month" },
          ]}
          value={kind}
          onChange={setKind}
        />
        <SearchableSelect
          aria-label="Period"
          value={period.id}
          onChange={setChosen}
          options={periods.map((p) => ({
            value: p.id,
            label: describePeriod(p),
          }))}
          className="w-52 max-sm:w-full"
        />
        <SearchableSelect
          aria-label="Project"
          value={project}
          onChange={setProject}
          options={[
            { value: "all", label: "All projects" },
            ...list.data.projects.map((name) => ({ value: name, label: name })),
          ]}
          className="w-40 max-sm:w-full"
        />
        <Button
          className="max-sm:w-full sm:ml-auto"
          nativeButton={false}
          render={<a href={fuguReportUrl(period.id, only)} download />}
        >
          <DownloadSimpleIcon className="size-4" />
          Download PDF
        </Button>
      </div>

      <LoadError what="the report" query={report} />
      {report.data && <Report report={report.data} />}
    </div>
  )
}

function Report({ report }: { report: FuguReport }) {
  const totals = [
    ["Requests stopped", report.stopped, report.before.stopped],
    ["Passed with a match", report.passed, report.before.passed],
    ["Addresses banned", report.banned, report.before.banned],
  ] as const
  const unit = report.days.length === 7 ? "week" : "month"

  return (
    <div className="tk-enter space-y-8 border border-border bg-card p-5 sm:p-6">
      <dl className="grid gap-4 sm:grid-cols-3">
        {totals.map(([label, now, before]) => (
          <div key={label} className="flex flex-col-reverse">
            <dt className="text-xs text-muted-foreground">
              {label}
              {report.hasBefore && (
                <span className="block">
                  {number(before)} in the {unit} before
                </span>
              )}
            </dt>
            <dd className="text-2xl font-semibold text-foreground tabular-nums">
              {number(now)}
            </dd>
          </div>
        ))}
      </dl>

      <Days report={report} />

      <div className="grid gap-8 lg:grid-cols-2">
        <Table
          head={["Service", "Stopped", "Passed", "Bans"]}
          rows={report.services.map((s) => [
            s.name,
            s.stopped,
            s.passed,
            s.banned,
          ])}
        />
        <Table
          head={["Rule", "Matches"]}
          rows={report.rules.slice(0, 10).map((r) => [r.name, r.n])}
          mono
        />
      </div>
    </div>
  )
}

/** A bar for each day, the passed requests above the stopped ones. */
function Days({ report: { days, period } }: { report: FuguReport }) {
  const top = Math.max(...days.map((d) => d.stopped + d.passed))
  if (top === 0) {
    return (
      <p className="text-sm text-foreground">
        Fugu caught no requests in this time.
      </p>
    )
  }
  const week = days.length === 7

  return (
    <figure className="space-y-3">
      <figcaption className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <span className="size-2 bg-destructive" />
          Stopped
        </span>
        <span className="flex items-center gap-1.5">
          <span className="size-2 bg-amber-500" />
          Passed with a match
        </span>
        <span className="ml-auto tabular-nums">
          Most on one day: {number(top)}
        </span>
      </figcaption>
      <ol className="flex h-44 items-stretch gap-px border-b border-border sm:gap-1">
        {days.map((d, i) => {
          const date = new Date(period.first)
          date.setUTCDate(date.getUTCDate() + i)
          const name = date.toLocaleDateString("en-GB", {
            weekday: "short",
            day: "numeric",
            month: "long",
            timeZone: "UTC",
          })
          const text = `${name}: ${number(d.stopped)} stopped, ${number(d.passed)} passed`
          return (
            <li
              key={i}
              title={text}
              className="relative flex min-w-0 flex-1 flex-col justify-end"
            >
              <span className="sr-only">{text}</span>
              <span
                className="mx-[12%] bg-amber-500"
                style={{ height: `${(d.passed / top) * 100}%` }}
              />
              <span
                className="mx-[12%] bg-destructive"
                style={{ height: `${(d.stopped / top) * 100}%` }}
              />
            </li>
          )
        })}
      </ol>
      <div
        aria-hidden="true"
        className="-mt-2 flex gap-px text-center text-[11px] text-muted-foreground tabular-nums sm:gap-1"
      >
        {days.map((_, i) => {
          const date = new Date(period.first)
          date.setUTCDate(date.getUTCDate() + i)
          return (
            <span
              key={i}
              className={cn(
                "min-w-0 flex-1",
                !week && i % 5 !== 0 && "max-md:invisible"
              )}
            >
              {week
                ? date.toLocaleDateString("en-GB", {
                    weekday: "short",
                    timeZone: "UTC",
                  })
                : date.getUTCDate()}
            </span>
          )
        })}
      </div>
    </figure>
  )
}

function Table({
  head,
  rows,
  mono,
}: {
  head: string[]
  rows: (string | number)[][]
  mono?: boolean
}) {
  if (rows.length === 0) return null
  return (
    <table className="w-full self-start text-left text-[13px] tabular-nums">
      <thead className="text-xs text-muted-foreground">
        <tr>
          {head.map((text, i) => (
            <th
              key={text}
              className={cn("py-1 font-normal", i > 0 && "pl-3 text-right")}
            >
              {text}
            </th>
          ))}
        </tr>
      </thead>
      <tbody className="divide-y divide-border border-t border-border">
        {rows.map(([name, ...values], i) => (
          <tr key={i}>
            <th
              className={cn(
                "py-2 font-normal wrap-anywhere text-foreground",
                mono && "font-mono text-xs"
              )}
            >
              {name}
            </th>
            {values.map((n, col) => (
              <td key={col} className="py-2 pl-3 text-right text-foreground">
                {number(Number(n))}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}
