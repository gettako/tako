import { Suspense } from "react"
import { Metadata } from "next"

import { ClusterMonitorView } from "@/components/monitor/cluster-monitor-view"

export const metadata: Metadata = {
  title: "Monitoring",
  description: "CPU, memory and services across all nodes.",
}

export default function MonitorPage() {
  return (
    <Suspense fallback={null}>
      <ClusterMonitorView />
    </Suspense>
  )
}
