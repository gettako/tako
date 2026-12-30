"use client"
import * as React from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"

import { LoginForm } from "@/components/login-form"
import { TakoLockup } from "@/components/ui/tako-lockup"
import { ThemeToggle } from "@/components/theme-toggle"
import { usePlatformData } from "@/context/platform-data-context"

export function LoginView() {
  const router = useRouter()
  const { status } = usePlatformData()
  // Not known while the page is rendered on the server.
  const host = React.useSyncExternalStore(
    () => () => {},
    () => window.location.host,
    () => ""
  )

  React.useEffect(() => {
    if (status === "authenticated") {
      router.replace("/dashboard")
    }
  }, [status, router])

  return (
    <div className="grid min-h-svh bg-[var(--tk-panel-frame)] lg:grid-cols-2">
      <aside className="tk-frame relative m-5 mr-0 hidden flex-col justify-between overflow-hidden rounded-[var(--tk-arch)] border border-border p-10 lg:flex">
        <Link href="/login" className="relative flex items-center">
          <TakoLockup height={32} />
        </Link>

        <div aria-hidden="true" className="tk-login-map">
          <div />
          <div />
        </div>
        <div className="relative space-y-6">
          <h2 className="font-heading text-[28px] leading-9 font-medium text-foreground">
            Deploy to your own servers.
          </h2>

          <div className="flex items-end justify-between gap-6 text-xs text-muted-foreground">
            <div className="min-w-0">
              <p>Signing in to</p>
              <p className="mt-1 truncate font-mono text-foreground">
                {host || "\u00a0"}
              </p>
            </div>
            <a
              href="https://docs.gettako.dev"
              target="_blank"
              rel="noopener noreferrer"
              className="shrink-0 underline underline-offset-4"
            >
              Documentation
            </a>
          </div>
        </div>
      </aside>

      <div className="flex min-h-svh flex-col">
        <header className="flex h-16 items-center justify-between px-6 lg:justify-end lg:px-10">
          <Link href="/login" className="lg:hidden">
            <TakoLockup height={32} />
          </Link>
          <ThemeToggle />
        </header>
        <main className="flex flex-1 items-center justify-center px-6 pb-16">
          <div className="w-full max-w-sm">
            <LoginForm />
          </div>
        </main>
      </div>
    </div>
  )
}
