"use client"

import * as React from "react"
import { GearIcon } from "@phosphor-icons/react"
import { motion } from "motion/react"

import { FuguEventsView } from "@/components/fugu/fugu-events-view"
import { FuguReportsTab } from "@/components/fugu/fugu-reports-tab"
import { FuguReviewTab } from "@/components/fugu/fugu-review-tab"
import { FuguRulesPanel } from "@/components/fugu/fugu-rules-panel"
import { FuguSettingsDialog } from "@/components/fugu/fugu-settings-dialog"
import { FuguServicesTab } from "@/components/fugu/fugu-services-tab"
import { PageHeader } from "@/components/layout/page-header"
import { TabBar } from "@/components/ui/tab-bar"
import { usePlatformData } from "@/context/platform-data-context"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { useUrlParam } from "@/hooks/use-url-param"
import { isAdminRole } from "@/lib/roles"

type Tab = "requests" | "services" | "rules" | "review" | "reports"

/** Fugu for all services. Review and Reports need Tako Pro. */
export function FuguView() {
  const { currentUser } = usePlatformData()
  const [isChangingSettings, setIsChangingSettings] = React.useState(false)
  const { data: pro } = useTakoPro()
  const status = pro?.installed ? pro.status : undefined

  const tabs: { id: Tab; label: string }[] = [
    { id: "requests", label: "Requests" },
    { id: "services", label: "Services" },
    { id: "rules", label: "Rules" },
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

  return (
    <div className="space-y-6">
      <PageHeader
        title="Fugu WAF"
        description="Checks requests before they reach your services."
        primary={
          isAdminRole(currentUser.role)
            ? {
                label: "Settings",
                icon: GearIcon,
                variant: "outline",
                onClick: () => setIsChangingSettings(true),
              }
            : undefined
        }
      />

      <TabBar label="Fugu" tabs={tabs} value={tab} onChange={setTab} />

      <motion.div
        key={tab}
        initial={{ opacity: 0, y: 4 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
      >
        {tab === "requests" && <FuguEventsView />}
        {tab === "services" && <FuguServicesTab />}
        {tab === "rules" && <FuguRulesPanel />}
        {tab === "review" && <FuguReviewTab />}
        {tab === "reports" && <FuguReportsTab />}
      </motion.div>

      {isChangingSettings && (
        <FuguSettingsDialog onClose={() => setIsChangingSettings(false)} />
      )}
    </div>
  )
}
