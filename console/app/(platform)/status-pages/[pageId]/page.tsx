import type { Metadata } from "next"

import { StatusPageEditor } from "@/components/status-pages/status-page-editor"

export const metadata: Metadata = {
  title: "Edit a status page",
  description: "The services, labels and groups of a public status page.",
}

/** The ID "new" adds a page. */
export default async function StatusPagePage({
  params,
}: {
  params: Promise<{ pageId: string }>
}) {
  const { pageId } = await params
  return <StatusPageEditor key={pageId} pageId={pageId} />
}
