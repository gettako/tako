import { Suspense } from "react"
import type { Metadata } from "next"

import { LiveTrafficView } from "@/components/live/live-traffic-view"

export const metadata: Metadata = {
  title: "Live Traffic",
  description: "Nodes on a world map and the live Traefik access log.",
}

export default function LivePage() {
  return (
    <Suspense fallback={null}>
      <LiveTrafficView />
    </Suspense>
  )
}
