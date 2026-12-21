import type { Metadata } from "next"

import { ErrorView } from "@/components/error/error-view"

export const metadata: Metadata = {
  title: "500 - Internal Server Error",
  description: "An unexpected system error occurred on this Tako cluster.",
}

export default function InternalErrorPage() {
  return (
    <ErrorView
      statusCode="500"
      title="Internal Server Error"
      description="Something failed in the console. Containers on your nodes keep running."
      diagnosticInfo={{
        digest: "ERR_500",
        message:
          "The request timed out.",
      }}
    />
  )
}
