import type { NextConfig } from "next"

const nextConfig: NextConfig = {
  output: "standalone",
  typedRoutes: true,
  experimental: { optimizePackageImports: ["@phosphor-icons/react"] },
  // Every <Image> is unoptimized already, so the optimizer and its sharp binaries stay out.
  images: { unoptimized: true },
  outputFileTracingExcludes: {
    "**/*": ["node_modules/@img/**", "node_modules/sharp/**"],
  },
  env: {
    NEXT_PUBLIC_TAKO_SERVER_URL:
      process.env.NEXT_PUBLIC_TAKO_SERVER_URL ||
      process.env.TAKO_SERVER_URL ||
      "",
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          {
            key: "X-Frame-Options",
            value: "DENY",
          },
          {
            key: "X-Content-Type-Options",
            value: "nosniff",
          },
          {
            key: "Referrer-Policy",
            value: "strict-origin-when-cross-origin",
          },
          {
            key: "Permissions-Policy",
            value: "camera=(), microphone=(), geolocation=()",
          },
          {
            key: "Content-Security-Policy",
            value:
              "default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://avatars.githubusercontent.com; font-src 'self' data:; connect-src 'self' ws: wss: http: https:;",
          },
        ],
      },
      {
        // The rule above replaces the server's own header. Icons come from outside, and an SVG
        // opened on its own would run its scripts in the console's origin.
        source: "/api/v1/services/:id/icon",
        headers: [
          {
            key: "Content-Security-Policy",
            value: "default-src 'none'; style-src 'unsafe-inline'; sandbox",
          },
        ],
      },
    ]
  },
  async redirects() {
    return [
      {
        source: "/logs",
        destination: "/audit-logs",
        permanent: false,
      },
    ]
  },
}

export default nextConfig
