"use client"

import { FuguEventsView } from "@/components/fugu/fugu-events-view"
import { FuguProTab } from "@/components/fugu/fugu-pro-tab"
import { FuguReportsTab } from "@/components/fugu/fugu-reports-tab"
import { FuguReviewTab } from "@/components/fugu/fugu-review-tab"
import { PageHeader } from "@/components/layout/page-header"
import { TabBar } from "@/components/ui/tab-bar"
import { usePlatformData } from "@/context/platform-data-context"
import { useFuguPro } from "@/hooks/use-fugu-pro"
import { useUrlParam } from "@/hooks/use-url-param"
import { isAdminRole } from "@/lib/roles"

type Tab = "requests" | "review" | "reports" | "pro"

/** Fugu for all services. Without Tako Pro there is the list of requests, and for an admin the offer. */
export function FuguView() {
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const { data: pro } = useFuguPro()
  const status = pro?.installed ? pro.status : undefined

  const tabs: { id: Tab; label: string }[] = [
    { id: "requests", label: "Requests" },
    ...(status?.pro ? [{ id: "review" as const, label: "Review" }] : []),
    // The old reports stay after the end of a licence.
    ...(status?.licenseId
      ? [{ id: "reports" as const, label: "Reports" }]
      : []),
    ...(isAdmin ? [{ id: "pro" as const, label: "Pro" }] : []),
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
      <PageHeader title="Fugu" />
      {bar}
      {tab === "review" && <FuguReviewTab />}
      {tab === "reports" && <FuguReportsTab />}
      {tab === "pro" && <FuguProTab />}
    </div>
  )
}
