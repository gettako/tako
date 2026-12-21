import type { Metadata } from "next"
import { Inter, Plus_Jakarta_Sans } from "next/font/google"
import localFont from "next/font/local"

import "./globals.css"
import { Providers } from "@/app/providers"
import { PlatformDataProvider } from "@/context/platform-data-context"
import { ThemeProvider } from "@/components/theme-provider"
import { siteConfig } from "@/config/site"
import { cn } from "@/lib/utils"

const inter = Inter({ subsets: ["latin"], variable: "--font-sans" })

const fontHeading = Plus_Jakarta_Sans({
  subsets: ["latin"],
  weight: ["600", "700"],
  variable: "--font-heading",
})

const fontMono = localFont({
  src: "./fonts/Iosevka-Regular-latin.woff2",
  weight: "400",
  display: "swap",
  variable: "--font-mono",
})

export const metadata: Metadata = {
  title: {
    default: siteConfig.name,
    template: `%s | ${siteConfig.name}`,
  },
  description: siteConfig.description,
}

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode
}>) {
  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={cn(
        "antialiased",
        fontMono.variable,
        fontHeading.variable,
        "font-sans",
        inter.variable
      )}
    >
      <body>
        <ThemeProvider>
          <Providers>
            <PlatformDataProvider>{children}</PlatformDataProvider>
          </Providers>
        </ThemeProvider>
      </body>
    </html>
  )
}
