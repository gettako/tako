"use client"
import * as React from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"

import { LoginForm } from "@/components/login-form"
import { TakoLogo } from "@/components/ui/tako-logo"
import { ThemeToggle } from "@/components/theme-toggle"
import { siteConfig } from "@/config/site"
import { usePlatformData } from "@/context/platform-data-context"

export function LoginView() {
  const router = useRouter()
  const { status } = usePlatformData()
  const [host, setHost] = React.useState("")

  React.useEffect(() => {
    if (status === "authenticated") {
      router.replace("/dashboard")
    }
  }, [status, router])

  React.useEffect(() => {
    setHost(window.location.host)
  }, [])

  return (
    <div className="grid min-h-svh lg:grid-cols-2">
      <aside className="hidden flex-col justify-between border-r border-border bg-muted p-10 lg:flex">
        <Link href="/login" className="flex items-center gap-2.5">
          <TakoLogo className="size-8" />
          <span className="font-heading text-base font-semibold text-foreground">
            {siteConfig.name}
          </span>
        </Link>

        <div className="max-w-md">
          <h2 className="font-heading text-[28px] leading-9 font-bold text-foreground">
            Ship to every server you own.
          </h2>
          <p className="mt-4 text-sm text-muted-foreground">
            A self-hosted deploy platform. Push to GitHub and {siteConfig.name}{" "}
            builds your Dockerfile, health-checks the release and routes your
            domain over HTTPS, on your own VPSes.
          </p>
        </div>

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
      </aside>

      <div className="flex min-h-svh flex-col bg-background">
        <header className="flex h-16 items-center justify-between px-6 lg:justify-end lg:px-10">
          <Link href="/login" className="flex items-center gap-2.5 lg:hidden">
            <TakoLogo className="size-8" />
            <span className="font-heading text-base font-semibold text-foreground">
              {siteConfig.name}
            </span>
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
