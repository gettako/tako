import type { Metadata } from "next"

import { FuguEventsView } from "@/components/fugu/fugu-events-view"

export const metadata: Metadata = {
  title: "Fugu",
  description: "Requests that Fugu caught, from all services.",
}

export default function FuguPage() {
  return <FuguEventsView />
}
