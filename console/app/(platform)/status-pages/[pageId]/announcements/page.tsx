import type { Metadata } from "next"

import { AnnouncementsView } from "@/components/status-pages/announcements-view"

export const metadata: Metadata = {
  title: "Announcements",
  description: "Problems and planned maintenance on a public status page.",
}

export default async function AnnouncementsPage({
  params,
}: {
  params: Promise<{ pageId: string }>
}) {
  const { pageId } = await params
  return <AnnouncementsView key={pageId} pageId={pageId} />
}
