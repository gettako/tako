"use client"

import * as React from "react"
import "./globals.css"

import { ErrorView } from "@/components/error/error-view"

export default function GlobalError({
  error,
  reset,
}: {
  error: Error & { digest?: string }
  reset: () => void
}) {
  React.useEffect(() => {
    // Retain fatal root layout error with stack trace
    console.error("[Tako Global Fatal Layout Error]", error)
  }, [error])

  return (
    <html lang="en" className="dark">
      <body className="bg-background text-foreground antialiased">
        <ErrorView
          statusCode="500"
          title="Critical Root Layout Fault"
          description="The console failed to load. Containers on your nodes keep running."
          diagnosticInfo={{
            digest: error.digest,
            message: error.message,
            stack: error.stack,
          }}
          onReset={reset}
        />
      </body>
    </html>
  )
}
