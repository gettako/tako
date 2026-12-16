import { describe, expect, it } from "bun:test"

import { formatRawEnv, parseRawEnv } from "../services/env.service"

describe("parseRawEnv", () => {
  it("parses KEY=VALUE lines", () => {
    expect(parseRawEnv("FOO=bar\nBAZ=qux")).toEqual([
      { key: "FOO", value: "bar", isSecret: false },
      { key: "BAZ", value: "qux", isSecret: false },
    ])
  })

  it("skips blank lines and comments", () => {
    expect(parseRawEnv("\n# a comment\nFOO=bar\n   \n#another\n")).toEqual([
      { key: "FOO", value: "bar", isSecret: false },
    ])
  })

  it("strips matching single or double quotes around the value", () => {
    expect(parseRawEnv('FOO="bar"\nBAZ=\'qux\'')).toEqual([
      { key: "FOO", value: "bar", isSecret: false },
      { key: "BAZ", value: "qux", isSecret: false },
    ])
  })

  it("does not strip mismatched quotes", () => {
    expect(parseRawEnv("FOO=\"bar'")).toEqual([
      { key: "FOO", value: "\"bar'", isSecret: false },
    ])
  })

  it("flags keys or raw lines that look like secrets, keys, or tokens", () => {
    const result = parseRawEnv(
      "API_SECRET=abc\nAPI_KEY=def\nAUTH_TOKEN=ghi\nPLAIN=jkl"
    )
    expect(result).toEqual([
      { key: "API_SECRET", value: "abc", isSecret: true },
      { key: "API_KEY", value: "def", isSecret: true },
      { key: "AUTH_TOKEN", value: "ghi", isSecret: true },
      { key: "PLAIN", value: "jkl", isSecret: false },
    ])
  })

  it("treats a key with no '=' as a key with an empty value", () => {
    expect(parseRawEnv("STANDALONE_FLAG")).toEqual([
      { key: "STANDALONE_FLAG", value: "", isSecret: false },
    ])
  })

  it("drops lines that reduce to an empty key", () => {
    expect(parseRawEnv("=value\n   =also-empty")).toEqual([])
  })

  it("returns an empty array for empty input", () => {
    expect(parseRawEnv("")).toEqual([])
  })
})

describe("formatRawEnv", () => {
  it("joins KEY=VALUE pairs with newlines", () => {
    expect(
      formatRawEnv([
        { key: "FOO", value: "bar" },
        { key: "BAZ", value: "qux" },
      ])
    ).toBe("FOO=bar\nBAZ=qux")
  })

  it("returns an empty string for an empty list", () => {
    expect(formatRawEnv([])).toBe("")
  })

  it("round-trips through parseRawEnv for simple values", () => {
    const original = [
      { key: "A", value: "1" },
      { key: "B", value: "two" },
    ]
    const parsed = parseRawEnv(formatRawEnv(original))
    expect(parsed.map((p) => ({ key: p.key, value: p.value }))).toEqual(original)
  })
})
