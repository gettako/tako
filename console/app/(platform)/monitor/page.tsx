import { Suspense } from "react"
import { Metadata } from "next"

import { ClusterMonitorView } from "@/components/monitor/cluster-monitor-view"

export const metadata: Metadata = {
  title: "Cluster Monitor",
  description:
    "Aggregate cluster compute, memory and container figures, and resource trends for every node.",
}

export default function MonitorPage() {
  return (
    <Suspense fallback={null}>
      <ClusterMonitorView />
    </Suspense>
  )
}
