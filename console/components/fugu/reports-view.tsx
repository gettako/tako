"use client"

import { ChartBarIcon } from "@phosphor-icons/react"

import { FuguReportsTab } from "@/components/fugu/fugu-reports-tab"
import { PageHeader } from "@/components/layout/page-header"
import { EmptyState } from "@/components/ui/empty-state"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { canOpenFeature } from "@/lib/tako-pro"

/** The reports of Tako Pro for a cluster without Fugu. */
export function ReportsView() {
  const { data: pro } = useTakoPro()
  return (
    <div className="space-y-6">
      <PageHeader title="Reports" />
      {pro &&
        (pro.installed && canOpenFeature(pro.status, "reports") ? (
          <FuguReportsTab />
        ) : (
          <EmptyState
            icon={ChartBarIcon}
            title="No reports"
            description="Reports need a license of Tako Pro."
          />
        ))}
    </div>
  )
}
