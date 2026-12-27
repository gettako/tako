"use client"

import { FuguEventsView } from "@/components/fugu/fugu-events-view"
import { FuguReportsTab } from "@/components/fugu/fugu-reports-tab"
import { FuguReviewTab } from "@/components/fugu/fugu-review-tab"
import { PageHeader } from "@/components/layout/page-header"
import { TabBar } from "@/components/ui/tab-bar"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { useUrlParam } from "@/hooks/use-url-param"

type Tab = "requests" | "review" | "reports"

/** Fugu for all services. Without Tako Pro there is only the list of requests. */
export function FuguView() {
  const { data: pro } = useTakoPro()
  const status = pro?.installed ? pro.status : undefined

  const tabs: { id: Tab; label: string }[] = [
    { id: "requests", label: "Requests" },
    ...(status?.pro ? [{ id: "review" as const, label: "Review" }] : []),
    // The old reports stay after the end of a licence.
    ...(status?.licenseId
      ? [{ id: "reports" as const, label: "Reports" }]
      : []),
  ]
  const [tab, setTab] = useUrlParam(
    "tab",
    tabs.map(({ id }) => id)
  )

  const bar = tabs.length > 1 && (
    <TabBar label="Fugu" tabs={tabs} value={tab} onChange={setTab} />
  )

  if (tab === "requests") return <FuguEventsView tabs={bar} />
  return (
    <div className="space-y-6">
      <PageHeader title="Fugu WAF" />
      {bar}
      {tab === "review" && <FuguReviewTab />}
      {tab === "reports" && <FuguReportsTab />}
    </div>
  )
}
