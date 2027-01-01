import type { Metadata } from "next"

import { ReportsView } from "@/components/fugu/reports-view"

export const metadata: Metadata = {
  title: "Reports",
  description: "Uptime and caught requests by week, month and year.",
}

export default function ReportsPage() {
  return <ReportsView />
}
