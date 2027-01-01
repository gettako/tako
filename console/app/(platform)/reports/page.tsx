import type { Metadata } from "next"

import { ReportsView } from "@/components/fugu/reports-view"

export const metadata: Metadata = {
  title: "Reports",
  description: "The uptime of your services in each week and month.",
}

export default function ReportsPage() {
  return <ReportsView />
}
