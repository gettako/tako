import { describe, expect, it } from "bun:test"

import { COMPOSE_TEMPLATES } from "../components/services/create-service/templates"

// #332
describe("compose templates", () => {
  for (const template of COMPOSE_TEMPLATES) {
    it(`${template.id} uses no image that is not published`, () => {
      expect(template.content).not.toContain("ghcr.io/gettako/")
    })

    it(`${template.id} has every password generated`, () => {
      const read = [...template.content.matchAll(/\$\{(\w+)\}/g)].map(
        (m) => m[1]
      )
      expect([...new Set(read)]).toEqual(template.passwords)
      expect(template.content).not.toMatch(/PASSWORD=(?!\$\{)/)
      expect(template.content).not.toMatch(/:\/\/\w+:(?!\$\{)[^@\s]+@/)
    })
  }
})
