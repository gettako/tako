import type { Metadata } from "next"

import { StatusPagesView } from "@/components/status-pages/status-pages-view"

export const metadata: Metadata = {
  title: "Status Pages",
  description: "Public pages that show whether your services are up.",
}

export default function StatusPagesPage() {
  return <StatusPagesView />
}
