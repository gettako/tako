import type { Metadata } from "next"

import { ErrorView } from "@/components/error/error-view"

export const metadata: Metadata = {
  title: "403 - Access Forbidden",
  description:
    "Your role does not allow this.",
}

export default function ForbiddenRoutePage() {
  return (
    <ErrorView
      statusCode="403"
      title="Access Forbidden"
      description="Your role does not allow this. Ask an admin if you need more access."
    />
  )
}
