import type { Metadata } from "next"

import { ErrorView } from "@/components/error/error-view"

export const metadata: Metadata = {
  title: "404 - Route Not Found",
  description:
    "That page was not found.",
}

export default function RouteNotFoundPage() {
  return (
    <ErrorView
      statusCode="404"
      title="Page or Resource Not Found"
      description="It may have been deleted, moved, or typed incorrectly."
    />
  )
}
