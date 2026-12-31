"use client"

import * as React from "react"
import {
  ChartBarIcon,
  DownloadSimpleIcon,
  EnvelopeSimpleIcon,
} from "@phosphor-icons/react"

import { AddressButton } from "@/components/fugu/address-dialog"
import { GeoCredit } from "@/components/fugu/geo-credit"
import { ReportMailDialog } from "@/components/fugu/report-mail-dialog"
import { Button, buttonVariants } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { Flag } from "@/components/ui/flag"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { Segmented } from "@/components/ui/segmented"
import { useFuguRules, useFuguSources } from "@/hooks/use-fugu"
import {
  useFuguReport,
  useFuguReports,
  useReportMailings,
} from "@/hooks/use-tako-pro"
import { countryFlag, countryName } from "@/lib/adapters"
import { describeRule } from "@/lib/fugu"
import { describePeriod } from "@/lib/tako-pro"
import { cn } from "@/lib/utils"
import { fuguReportUrl, type FuguReport } from "@/services/tako-pro.service"

const number = (n: number) => n.toLocaleString("en-US")

export function FuguReportsTab({ canEmail }: { canEmail: boolean }) {
  const mailings = useReportMailings(canEmail)
  const [isMailOpen, setIsMailOpen] = React.useState(false)
  const list = useFuguReports()
  const [kind, setKind] = React.useState<"weeks" | "months">("weeks")
  const [chosen, setChosen] = React.useState("")
  const [project, setProject] = React.useState("all")

  const periods = list.data?.[kind] ?? []
  const period = periods.find((p) => p.id === chosen) ?? periods[0]
  const only = project === "all" ? "" : project
  const report = useFuguReport(period?.id, only)
  const failed = mailings.data?.mailings.find(({ error }) => error)?.error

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
        <div className="flex gap-2 max-sm:w-full max-sm:flex-col sm:ml-auto">
          {mailings.data && (
            <Button
              type="button"
              variant="outline"
              onClick={() => setIsMailOpen(true)}
            >
              <EnvelopeSimpleIcon />
              Email Reports
            </Button>
          )}
          <a
            href={fuguReportUrl(period.id, only)}
            download
            className={buttonVariants()}
          >
            <DownloadSimpleIcon />
            Download PDF
          </a>
        </div>
      </div>
      {failed && (
        <p
          role="alert"
          className="border border-destructive/30 bg-destructive/10 p-3 text-xs wrap-anywhere text-destructive"
        >
          A report by email did not go out. {failed}
        </p>
      )}
      {isMailOpen && mailings.data && (
        <ReportMailDialog
          current={mailings.data}
          projects={list.data.projects}
          onClose={() => setIsMailOpen(false)}
        />
      )}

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
      {report.summary && (
        <p className="max-w-prose text-sm text-pretty text-foreground">
          {report.summary}
        </p>
      )}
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
          rows={report.services.map((s) => ({
            key: s.name,
            name: s.name,
            values: [s.stopped, s.passed, s.banned],
          }))}
        />
        <Rules rules={report.rules.slice(0, 10)} />
        {report.stopped + report.passed > 0 && <Sources report={report} />}
      </div>
    </div>
  )
}

function Rules({ rules }: { rules: FuguReport["rules"] }) {
  const own = useFuguRules().data
  return (
    <Table
      head={["Rule", "Matches"]}
      rows={rules.map(({ name, label, n }) => {
        const mine = own?.find((rule) => name === `fugu:${rule.id}`)?.name
        const words = mine ?? label ?? describeRule(name) ?? name
        return {
          key: name,
          name: (
            <>
              {words}
              {words !== name && (
                <span className="block font-mono text-[11px] text-muted-foreground">
                  {mine ? "Your rule" : name}
                </span>
              )}
            </>
          ),
          values: [n],
        }
      })}
    />
  )
}

/**
 * Where the requests came from. Tako Pro keeps the countries as long as the report, but no address:
 * those are from the requests that the master still has.
 */
function Sources({ report }: { report: FuguReport }) {
  const sources = useFuguSources(report.period, report.project)
  const total = report.stopped + report.passed
  const { countries = [], located = 0 } = report
  const { addresses = [], requests = 0 } = sources.data ?? {}

  return (
    <>
      {countries.length > 0 && (
        <div className="space-y-2">
          <Table
            head={["Country", "Requests"]}
            rows={countries.map(({ country, n }) => ({
              key: country,
              name: (
                <span className="flex items-center gap-2">
                  <Flag
                    src={countryFlag(country)}
                    alt=""
                    width={18}
                    height={12}
                  />
                  {countryName(country)}
                </span>
              ),
              values: [n],
            }))}
          />
          {located < total && (
            <p className="text-xs text-muted-foreground">
              Known for {number(located)} of {number(total)} requests.
            </p>
          )}
          <GeoCredit />
        </div>
      )}
      <div className="space-y-2">
        <LoadError what="the addresses" query={sources} />
        <Table
          head={["Address", "Requests"]}
          rows={addresses.map(({ address, asOwner, events }) => ({
            key: address,
            name: (
              <>
                <AddressButton
                  address={address}
                  className="font-mono text-xs wrap-anywhere"
                />
                {asOwner && (
                  <span className="block text-xs text-muted-foreground">
                    {asOwner}
                  </span>
                )}
              </>
            ),
            values: [events],
          }))}
        />
        {sources.data && requests < total && (
          <p className="text-xs text-muted-foreground">
            {requests === 0
              ? "The addresses of this time are no longer kept."
              : `From the ${number(requests)} of ${number(total)} requests that are still kept.`}
          </p>
        )}
        {countries.length === 0 && addresses.some((a) => a.asOwner) && (
          <GeoCredit />
        )}
      </div>
    </>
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
}: {
  head: string[]
  rows: { key: string; name: React.ReactNode; values: number[] }[]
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
        {rows.map(({ key, name, values }) => (
          <tr key={key}>
            <th className="py-2 font-normal wrap-anywhere text-foreground">
              {name}
            </th>
            {values.map((n, col) => (
              <td key={col} className="py-2 pl-3 text-right text-foreground">
                {number(n)}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}
