"use client"

import { ArrowsClockwiseIcon, KeyIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { CodeHighlighter } from "@/components/ui/code-highlighter"
import { LoadError } from "@/components/ui/load-error"
import { useCreateDeployKey, useDeployKey } from "@/hooks/use-deploy-key"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"

/** The key that reads a private repository over SSH. */
export function DeployKey({ serviceId }: { serviceId: string }) {
  const query = useDeployKey(serviceId)
  const create = useCreateDeployKey(serviceId)
  if (!query.data) {
    return query.error ? (
      <LoadError what="the deploy key" query={query} />
    ) : null
  }
  const { key } = query.data

  const handleRotate = async () => {
    const confirmed = await confirmAction({
      title: "Rotate the deploy key?",
      description:
        "The current key stops working at once. Deploys fail until the new one is in the repository.",
      label: "Rotate Key",
      destructive: true,
    })
    if (confirmed) create.mutate()
  }

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-semibold text-foreground">
          Deploy Key
        </span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={create.isPending}
          onClick={() => (key ? void handleRotate() : create.mutate())}
        >
          {key ? <ArrowsClockwiseIcon /> : <KeyIcon />}
          {key ? "Rotate Key" : "Create Deploy Key"}
        </Button>
      </div>
      {key && (
        <>
          <CodeHighlighter code={key.publicKey} language="log" />
          <p className="text-xs text-muted-foreground">
            Add it to the repository as a read-only deploy key.
          </p>
        </>
      )}
      {create.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("create the deploy key", create.error)}
        </p>
      )}
    </div>
  )
}
