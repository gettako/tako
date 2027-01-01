import type { Metadata } from "next"
import { redirect } from "next/navigation"

import { FuguView } from "@/components/fugu/fugu-view"

export const metadata: Metadata = {
  title: "Fugu WAF",
  description: "Checks the requests to all services.",
}

export default async function FuguPage({
  searchParams,
}: {
  searchParams: Promise<{ tab?: string }>
}) {
  // The reports were a tab here.
  if ((await searchParams).tab === "reports") redirect("/reports")
  return <FuguView />
}
