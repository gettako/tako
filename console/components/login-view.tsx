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

  React.useEffect(() => {
    if (status === "authenticated") {
      router.replace("/dashboard")
    }
  }, [status, router])

  return (
    <div className="flex min-h-svh flex-col bg-background">
      <header className="flex h-16 items-center justify-between px-6 lg:px-10">
        <Link href="/login" className="flex items-center gap-2.5">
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
  )
}
