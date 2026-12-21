import type { Metadata } from "next"

import { ErrorView } from "@/components/error/error-view"

export const metadata: Metadata = {
  title: "503 - Service Unavailable",
  description:
    "Temporarily unavailable.",
}

export default function ServiceUnavailableRoutePage() {
  return (
    <ErrorView
      statusCode="503"
      title="Cluster Node Unavailable"
      description="The master or a node is not answering right now. Containers keep running."
      diagnosticInfo={{
        digest: "NODE_DRAIN_IN_PROGRESS",
        message:
          "Try again in a moment.",
      }}
    />
  )
}
