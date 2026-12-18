import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// The console must never send a node address, or the admin's own address, to a
// service outside this deployment. The fixture node has a public IP, which is
// what used to trigger a GeoIP lookup.
test.describe("No third-party requests", () => {
  for (const path of [
    "/dashboard",
    "/nodes",
    "/monitor",
    "/live",
    "/nodes/node-1",
  ]) {
    test(`${path} only talks to this deployment`, async ({ page, baseURL }) => {
      await mockApi(page, { authenticated: true })

      const own = new URL(baseURL ?? "http://127.0.0.1").origin
      const foreign: string[] = []
      page.on("request", (request) => {
        const url = new URL(request.url())
        if (url.protocol === "data:" || url.protocol === "blob:") return
        if (url.origin !== own) foreign.push(request.url())
      })

      await page.goto(path)
      // The node arrives over the event stream a moment after load; the old
      // lookup fired after that, so wait for it instead of for network idle.
      await page.waitForTimeout(2500)

      // Avatars come from api.dicebear.com / avatars.githubusercontent.com
      // and are not about nodes; everything else is a failure.
      const unexpected = foreign.filter(
        (url) =>
          !url.startsWith("https://api.dicebear.com/") &&
          !url.startsWith("https://avatars.githubusercontent.com/")
      )
      expect(unexpected).toEqual([])
    })
  }
})
