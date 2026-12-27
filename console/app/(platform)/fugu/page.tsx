import type { Metadata } from "next"

import { FuguView } from "@/components/fugu/fugu-view"

export const metadata: Metadata = {
  title: "Fugu WAF",
  description: "Requests that Fugu caught, from all services.",
}

export default function FuguPage() {
  return <FuguView />
}
