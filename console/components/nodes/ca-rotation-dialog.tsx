import { KeyIcon } from "@phosphor-icons/react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LoadError } from "@/components/ui/load-error"
import { apiGet, apiRequest } from "@/lib/api"
import { failureMessage } from "@/lib/failure"

interface RotationState {
  currentFingerprint: string
  nextFingerprint: string
  remainingNodes: string[]
}

const caRotationKey = ["nodes", "ca-rotation"] as const
const caRotationPath = "/system/ca-rotation"

export function CARotationDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const client = useQueryClient()
  const query = useQuery({
    queryKey: caRotationKey,
    queryFn: () => apiGet<RotationState>(caRotationPath),
    enabled: open,
    refetchInterval: open ? 5000 : false,
  })
  const action = useMutation({
    mutationFn: async (finish: boolean) => {
      let warning = ""
      const state = await apiRequest<RotationState>(
        finish ? caRotationPath + "/finalize" : caRotationPath,
        { method: "POST" },
        (headers) => {
          warning = headers.get("X-Tako-Warning") ?? ""
        }
      )
      return { state, warning }
    },
    onSuccess: async ({ state }) => {
      await client.cancelQueries({ queryKey: caRotationKey })
      client.setQueryData(caRotationKey, state)
    },
  })
  const state = query.data
  const pending = Boolean(state?.nextFingerprint)
  const waiting = state?.remainingNodes ?? []
  const close = (next: boolean) => {
    if (!action.isPending) {
      action.reset()
      onOpenChange(next)
    }
  }

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyIcon className="size-4 shrink-0 text-primary" />
            <span>Rotate the agent CA</span>
          </DialogTitle>
          <DialogDescription>
            Agents migrate on their next heartbeat. You can retire the old
            certificate authority once every enrolled node has reconnected.
          </DialogDescription>
        </DialogHeader>
        <LoadError what="CA rotation status" query={query} />
        {query.isPending && (
          <p className="text-xs text-muted-foreground">Loading CA status…</p>
        )}
        {state && (
          <dl className="space-y-2 text-xs">
            <dt className="text-muted-foreground">Current CA fingerprint</dt>
            <dd className="font-mono break-all">{state.currentFingerprint}</dd>
            {pending && (
              <>
                <dt className="text-muted-foreground">New CA fingerprint</dt>
                <dd className="font-mono break-all">{state.nextFingerprint}</dd>
              </>
            )}
          </dl>
        )}
        {pending &&
          (waiting.length > 0 ? (
            <div className="space-y-2 text-xs">
              <p>Waiting for these nodes to reconnect with the new CA:</p>
              <ul className="max-h-32 list-inside list-disc overflow-auto text-muted-foreground">
                {waiting.map((name, index) => (
                  <li key={name + index}>{name}</li>
                ))}
              </ul>
            </div>
          ) : (
            <p className="text-xs">
              All enrolled nodes have reconnected. Install commands already
              issued for the old CA will expire when you retire it.
            </p>
          ))}
        {action.error && (
          <p role="alert" className="text-xs text-destructive">
            {failureMessage("update CA rotation", action.error)}
          </p>
        )}
        {action.data?.warning && (
          <p role="alert" className="text-xs text-destructive">
            {action.data.warning}
          </p>
        )}
        {action.isSuccess && !pending && (
          <p role="status" className="text-xs">
            The new CA is active.
          </p>
        )}
        <DialogFooter>
          <Button
            variant="outline"
            size="sm"
            onClick={() => close(false)}
            disabled={action.isPending}
          >
            Close
          </Button>
          <Button
            size="sm"
            variant={pending ? "destructive" : "default"}
            disabled={
              !state || query.isError || waiting.length > 0 || action.isPending
            }
            onClick={() => action.mutate(pending)}
          >
            {pending ? "Retire old CA" : "Start rotation"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
