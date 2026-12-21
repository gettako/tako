"use client"

import * as React from "react"

import { ErrorView } from "@/components/error/error-view"

export default function ErrorPage({
  error,
  reset,
}: {
  error: Error & { digest?: string }
  reset: () => void
}) {
  React.useEffect(() => {
    // Retain full stack trace and error telemetry in development console
    console.error("[Tako Error Boundary Caught]", error)
  }, [error])

  return (
    <ErrorView
      statusCode="500"
      title="Internal Server Error"
      description="Something failed in the console. Containers on your nodes keep running."
      diagnosticInfo={{
        digest: error.digest,
        message: error.message,
        stack: error.stack,
      }}
      onReset={reset}
    />
  )
}
