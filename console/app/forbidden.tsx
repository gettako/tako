import { ErrorView } from "@/components/error/error-view"

export default function ForbiddenPage() {
  return (
    <>
      <title>403 - Access Forbidden | Tako</title>
      <ErrorView
        statusCode="403"
        title="Access Forbidden"
        description="Your role does not allow this. Ask an admin if you need more access."
      />
    </>
  )
}
