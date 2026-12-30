import type { Metadata } from "next"

import { FuguView } from "@/components/fugu/fugu-view"

export const metadata: Metadata = {
  title: "Fugu WAF",
  description: "Checks the requests to all services.",
}

export default function FuguPage() {
  return <FuguView />
}
