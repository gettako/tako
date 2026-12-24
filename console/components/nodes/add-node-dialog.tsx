"use client"

import * as React from "react"
import {
  ArrowsClockwiseIcon,
  CircleNotchIcon,
  HardDrivesIcon,
  TerminalIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { CodeHighlighter } from "@/components/ui/code-highlighter"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { DEFAULT_PORTS } from "@/lib/api"
import { useGenerateEnrollToken } from "@/hooks/use-nodes"
import { usePlatformData } from "@/context/platform-data-context"

export function AddNodeDialog({
  children,
  open,
  onOpenChange,
}: {
  children?: React.ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const { settings, nodes, systemVersion } = usePlatformData()
  // mutateAsync keeps its identity between renders; the mutation object does not.
  const { mutateAsync: generateToken, isPending: isLoading } =
    useGenerateEnrollToken()
  const [internalOpen, setInternalOpen] = React.useState(false)
  const isControlled = open !== undefined
  const isOpen = isControlled ? open : internalOpen
  const setIsOpen = isControlled ? onOpenChange! : setInternalOpen

  const [token, setToken] = React.useState<string | null>(null)
  const [caFingerprint, setCaFingerprint] = React.useState("")
  const [error, setError] = React.useState<string | null>(null)
  const [initialCount, setInitialCount] = React.useState(nodes.length)

  const grpcHost =
    settings.masterGrpcHost ||
    (typeof window !== "undefined" ? window.location.hostname : "127.0.0.1")
  const grpcPort = settings.masterGrpcPort || DEFAULT_PORTS.GRPC

  const requestToken = React.useCallback(async () => {
    setError(null)
    try {
      const generated = await generateToken()
      setToken(generated.token)
      setCaFingerprint(generated.caFingerprint)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to issue token")
    }
  }, [generateToken])

  const onOpened = React.useEffectEvent(() => {
    setInitialCount(nodes.length)
    if (!token) void requestToken()
  })

  // Once per opening: a request that failed waits for New token.
  React.useEffect(() => {
    if (!isOpen) return
    const timer = setTimeout(onOpened, 0)
    return () => clearTimeout(timer)
  }, [isOpen])

  // A worker runs the channel of its master: stable is the installer default, a source build is not.
  const channelFlag =
    systemVersion?.channel && systemVersion.channel !== "stable"
      ? " --nightly"
      : ""
  const joinCommand = token
    ? `curl -fsSL https://gettako.dev/install.sh | bash -s --${channelFlag} --agent \\
  --token '${token}' \\
  --ca-fingerprint '${caFingerprint}' \\
  --master '${grpcHost}:${grpcPort}'`
    : "Issuing enrollment token..."

  const newNodeConnected = nodes.length > initialCount

  return (
    <Dialog open={isOpen} onOpenChange={setIsOpen}>
      {children && <DialogTrigger render={children as React.ReactElement} />}
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <HardDrivesIcon className="size-4 shrink-0 text-primary" />
            <span>Connect node</span>
          </DialogTitle>
          <DialogDescription>
            This token lets one new agent join the master. Treat it as a secret.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-2">
          <div>
            <div className="flex items-center justify-between pb-1.5 font-mono text-xs text-muted-foreground">
              <span className="flex items-center gap-1.5 font-medium text-foreground">
                <TerminalIcon className="size-3.5" />
                Run on your Linux host with Docker installed:
              </span>
              <Button
                type="button"
                size="xs"
                variant="ghost"
                onClick={() => void requestToken()}
                disabled={isLoading}
                className="h-6 gap-1 px-2 text-xs"
              >
                {isLoading ? (
                  <CircleNotchIcon className="size-3 animate-spin" />
                ) : (
                  <ArrowsClockwiseIcon className="size-3" />
                )}
                <span>New token</span>
              </Button>
            </div>
            {(token || !error) && (
              <CodeHighlighter
                language="bash"
                code={joinCommand}
                showLineNumbers={false}
                showCopy={Boolean(token)}
                maxHeight="max-h-40"
              />
            )}
          </div>

          {error && (
            <div className="flex items-start gap-2 border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
              <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          {(token || !error) && (
            <output
              aria-live="polite"
              className="flex items-center gap-2 border border-border bg-muted/20 px-3 py-2 text-xs text-muted-foreground"
            >
              <span className="relative flex size-2 shrink-0">
                {!newNodeConnected && (
                  <span className="absolute inline-flex size-full animate-pulse rounded-full bg-emerald-500 opacity-50" />
                )}
                <span
                  className={
                    newNodeConnected
                      ? "relative inline-flex size-2 bg-emerald-500"
                      : "relative inline-flex size-2 bg-emerald-500"
                  }
                />
              </span>
              <span>
                {newNodeConnected
                  ? "A new node was registered. It should appear in the node list."
                  : "Waiting for the agent to register. Keep this dialog open to verify the connection."}
              </span>
            </output>
          )}
        </div>

        <DialogFooter>
          <DialogClose
            render={
              <Button variant="outline" size="sm">
                Close
              </Button>
            }
          />
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
