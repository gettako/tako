import { ErrorView } from "@/components/error/error-view"

export default function UnauthorizedPage() {
  return (
    <>
      <title>401 - Authentication Required | Tako</title>
      <ErrorView
        statusCode="401"
        title="Authentication Required"
        description="You are not signed in, or your session has expired."
      />
    </>
  )
}
