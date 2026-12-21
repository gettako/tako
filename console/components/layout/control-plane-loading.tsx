"use client"

import * as React from "react"
import { RefreshCw } from "lucide-react"

import { ThemeToggle } from "@/components/theme-toggle"
import { TakoLogo } from "@/components/ui/tako-logo"
import { cn } from "@/lib/utils"

export interface ControlPlaneLoadingProps {
  initialElapsed?: number
  forceShowTimeout?: boolean
  framelessCard?: boolean
}

export function ControlPlaneLoading({
  initialElapsed = 0,
  forceShowTimeout = false,
  framelessCard = false,
}: ControlPlaneLoadingProps = {}) {
  const [elapsedSeconds, setElapsedSeconds] = React.useState(initialElapsed)

  React.useEffect(() => {
    const timer = setInterval(() => setElapsedSeconds((prev) => prev + 1), 1000)
    return () => clearInterval(timer)
  }, [])

  const slow = forceShowTimeout || elapsedSeconds >= 10

  return (
    <div className="relative flex min-h-screen w-full flex-col items-center justify-center bg-background p-4 text-foreground select-none">
      <output className="sr-only" aria-live="polite">
        Connecting to control plane.
      </output>

      <div className="absolute top-4 right-4 z-20 sm:top-6 sm:right-6">
        <ThemeToggle />
      </div>

      <div
        className={cn(
          "flex w-full max-w-sm flex-col items-center p-8 text-center",
          !framelessCard && "tk-enter border border-border bg-card"
        )}
      >
        <TakoLogo className="size-12" />

        <h1 className="mt-6 text-xl leading-7 font-bold text-foreground">
          Connecting to control plane
        </h1>

        <div
          className="mt-5 h-0.5 w-44 animate-pulse bg-primary"
          aria-hidden="true"
        />

        {slow && (
          <div className="mt-6 border-t border-border pt-4 text-center text-xs text-muted-foreground">
            <p>Taking longer than usual.</p>
            <p className="mt-0.5">
              Check that the Tako daemon is running and its ports are
              reachable.
            </p>
            <button
              type="button"
              onClick={() => window.location.reload()}
              className="mt-3 inline-flex items-center gap-1.5 border border-border bg-background px-2.5 py-1 text-xs font-medium text-foreground transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
            >
              <RefreshCw className="size-3" aria-hidden="true" />
              Retry connection
            </button>
          </div>
        )}
      </div>
    </div>
  )
}
