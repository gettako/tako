import type { Metadata } from "next"

import { DashboardView } from "@/components/dashboard/dashboard-view"

export const metadata: Metadata = {
  title: "Dashboard",
  description: "Nodes, services and recent activity in this cluster.",
}

export default function DashboardPage() {
  return <DashboardView />
}
