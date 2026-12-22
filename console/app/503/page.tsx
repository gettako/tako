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
      title="Service unavailable"
      description="The server did not answer. Running containers are not affected."
      diagnosticInfo={{
        message:
          "Try again in a moment.",
      }}
    />
  )
}
