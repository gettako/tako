import type { Metadata } from "next"

import { ErrorView } from "@/components/error/error-view"

export const metadata: Metadata = {
  title: "401 - Authentication Required",
  description:
    "Sign in to continue.",
}

export default function UnauthorizedRoutePage() {
  return (
    <ErrorView
      statusCode="401"
      title="Authentication Required"
      description="You are not signed in, or your session has expired."
    />
  )
}
