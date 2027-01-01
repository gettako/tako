import { afterEach, describe, expect, it, mock } from "bun:test"

import {
  formatRawEnv,
  getServiceEnvVars,
  normalizeEnvVarsPayload,
  applyEnvPaste,
  editEnvRow,
  parseDotenv,
  previewEnvPaste,
  SECRET_MASK,
  setEnvRowSecret,
  updateServiceEnvVars,
  type SaveEnvVarItem,
} from "../services/env.service"

const parseRawEnv = (raw: string, current?: SaveEnvVarItem[]) =>
  parseDotenv(raw, current).items

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("normalizeEnvVarsPayload", () => {
  it("trims keys, coerces isSecret to boolean, and drops empty keys", () => {
    expect(
      normalizeEnvVarsPayload([
        { key: "  APP_ENV  ", value: "production" },
        { key: "SECRET_KEY", value: "s3cr3t", isSecret: true },
        { key: "   ", value: "ignored" },
      ])
    ).toEqual([
      { key: "APP_ENV", value: "production", isSecret: false },
      { key: "SECRET_KEY", value: "s3cr3t", isSecret: true },
    ])
  })
})

describe("updateServiceEnvVars contract", () => {
  it("sends PUT /api/v1/services/{id}/env with a plain JSON array [{key,value,isSecret}]", async () => {
    let capturedUrl = ""
    let capturedMethod = ""
    let capturedBody = ""

    globalThis.fetch = mock(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        capturedUrl = String(input)
        capturedMethod = init?.method || "GET"
        capturedBody = String(init?.body || "")
        return new Response(
          JSON.stringify([
            {
              id: "env-1",
              key: "APP_ENV",
              value: "production",
              isSecret: false,
            },
            { id: "env-2", key: "API_TOKEN", value: "tok", isSecret: true },
          ]),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    const result = await updateServiceEnvVars("srv-123", [
      { key: "APP_ENV", value: "production" },
      { key: "API_TOKEN", value: "tok", isSecret: true },
      { key: "", value: "should-be-dropped" },
    ])

    expect(capturedUrl).toBe("/api/v1/services/srv-123/env")
    expect(capturedMethod).toBe("PUT")

    const parsed = JSON.parse(capturedBody)
    expect(Array.isArray(parsed)).toBe(true)
    expect(parsed).toEqual([
      { key: "APP_ENV", value: "production", isSecret: false },
      { key: "API_TOKEN", value: "tok", isSecret: true },
    ])
    expect(result.redeployError).toBe("")
    expect(result.envVars).toEqual([
      { key: "APP_ENV", value: "production", isSecret: false },
      { key: "API_TOKEN", value: "tok", isSecret: true },
    ])
  })

  it("URL-encodes service IDs in GET and PUT /services/{id}/env", async () => {
    const seenUrls: string[] = []
    globalThis.fetch = mock(async (input: RequestInfo | URL) => {
      seenUrls.push(String(input))
      return new Response(
        JSON.stringify([
          { id: "env-1", key: "FOO", value: "bar", isSecret: false },
        ]),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    }) as unknown as typeof fetch

    const vars = await getServiceEnvVars("srv/alpha 1")
    await updateServiceEnvVars("srv/alpha 1", [{ key: "FOO", value: "bar" }])

    expect(seenUrls).toEqual([
      "/api/v1/services/srv%2Falpha%201/env",
      "/api/v1/services/srv%2Falpha%201/env",
    ])
    expect(vars).toEqual([{ key: "FOO", value: "bar", isSecret: false }])
  })
})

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
    expect(parseRawEnv("FOO=\"bar\"\nBAZ='qux'")).toEqual([
      { key: "FOO", value: "bar", isSecret: false },
      { key: "BAZ", value: "qux", isSecret: false },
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

  it("keeps a masked value secret when the variable is already stored as one", () => {
    expect(
      parseRawEnv("DB_PASS=••••••••\nPLAIN=x", [
        { key: "DB_PASS", value: "••••••••", isSecret: true },
      ])
    ).toEqual([
      { key: "DB_PASS", value: "••••••••", isSecret: true },
      { key: "PLAIN", value: "x", isSecret: false },
    ])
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
    expect(parsed.map((p) => ({ key: p.key, value: p.value }))).toEqual(
      original
    )
  })
})

describe("parseRawEnv export prefix", () => {
  it("accepts lines copied with `export `", () => {
    expect(
      parseRawEnv("export DB_HOST=db\nexport  PORT=80\n# c\nPLAIN=1").map(
        (e) => [e.key, e.value]
      )
    ).toEqual([
      ["DB_HOST", "db"],
      ["PORT", "80"],
      ["PLAIN", "1"],
    ])
  })
})

describe("previewEnvPaste", () => {
  const current = [
    { key: "A", value: "1", isSecret: false },
    { key: "B", value: "2", isSecret: false },
  ]
  const pasted = [
    { key: "A", value: "1", isSecret: false },
    { key: "B", value: "changed", isSecret: false },
    { key: "C", value: "3", isSecret: false },
  ]

  it("separates added, overwritten and unchanged keys", () => {
    const preview = previewEnvPaste(current, pasted)
    expect(preview.added.map((i) => i.key)).toEqual(["C"])
    expect(preview.overwritten.map((i) => i.key)).toEqual(["B"])
    expect(preview.unchanged.map((i) => i.key)).toEqual(["A"])
  })

  it("applies overwrites in place and appends new keys", () => {
    const result = applyEnvPaste(current, previewEnvPaste(current, pasted))
    expect(result.map((i) => `${i.key}=${i.value}`)).toEqual([
      "A=1",
      "B=changed",
      "C=3",
    ])
  })
})

describe("parseDotenv", () => {
  it("reads values that span lines and keeps line numbers right after them", () => {
    const { items, errors } = parseDotenv(
      'PEM="-----BEGIN-----\nabc\n-----END-----"\nnot valid=1\nLAST=x'
    )
    expect(items.map((i) => [i.key, i.value])).toEqual([
      ["PEM", "-----BEGIN-----\nabc\n-----END-----"],
      ["LAST", "x"],
    ])
    expect(errors).toEqual([{ line: 4, message: "not a valid variable name" }])
  })

  it("names the line of an unclosed quote and still reads the next one", () => {
    const { items, errors } = parseDotenv('A=1\nB="open\nC=3')
    expect(items.map((i) => i.key)).toEqual(["A", "C"])
    expect(errors.map((e) => e.line)).toEqual([2])
  })

  it("expands escapes in double quotes only", () => {
    const { items } = parseDotenv(`A="x\\ny"\nB='x\\ny'`)
    expect(items.map((i) => i.value)).toEqual(["x\ny", "x\\ny"])
  })

  it("drops trailing comments, but not a # inside a value", () => {
    const { items } = parseDotenv(
      "A=1 # note\nB=a#b\nC='x # y' # note\nD= # empty"
    )
    expect(items.map((i) => i.value)).toEqual(["1", "a#b", "x # y", ""])
  })

  it("takes the last value of a repeated key and accepts CRLF", () => {
    expect(parseDotenv("A=1\r\nA=2\r\n").items.map((i) => i.value)).toEqual([
      "2",
    ])
  })

  it("keeps an existing secret secret when its value changes", () => {
    const current = [{ key: "DB_PASS", value: "••••••••", isSecret: true }]
    expect(parseDotenv("DB_PASS=new", current).items[0].isSecret).toBe(true)
  })

  it("refuses a mask for a variable that has no stored secret", () => {
    const { items, errors } = parseDotenv("DB_PASS=••••••••")
    expect(items).toEqual([])
    expect(errors[0].line).toBe(1)
  })

  it("reads back what formatRawEnv writes", () => {
    for (const value of [
      "a\nb",
      'it\'s # \\n "q"\nz',
      " padded ",
      "x # y",
      "C:\\new",
      "\r\n'",
      '"quoted"',
    ]) {
      const { items, errors } = parseDotenv(formatRawEnv([{ key: "A", value }]))
      expect(errors).toEqual([])
      expect(items[0].value).toBe(value)
    }
  })
})

describe("variables missing from a paste", () => {
  const current = [
    { key: "A", value: "1" },
    { key: "B", value: "2" },
  ]
  const preview = previewEnvPaste(current, [{ key: "A", value: "9" }])

  it("are listed, kept by default and deleted only on request", () => {
    expect(preview.missing.map((i) => i.key)).toEqual(["B"])
    expect(applyEnvPaste(current, preview).map((i) => i.key)).toEqual([
      "A",
      "B",
    ])
    expect(applyEnvPaste(current, preview, true).map((i) => i.key)).toEqual([
      "A",
    ])
  })
})

describe("which variables are secrets", () => {
  const isSecret = (line: string, current?: SaveEnvVarItem[]) =>
    Boolean(parseDotenv(line, current).items[0].isSecret)

  it("recognises an address with a password in it", () => {
    for (const url of [
      "postgres://user:hunter2@db:5432/app",
      "redis://:hunter2@cache:6379",
      "mongodb+srv://user:p/ss@cluster.example.com",
      "https://user:hunter2@example.com/path",
    ]) {
      expect(isSecret(`DATABASE_URL=${url}`)).toBe(true)
    }
    for (const url of [
      "postgres://user@db:5432/app",
      "https://example.com:8443/path",
      "admin@example.com",
    ]) {
      expect(isSecret(`DATABASE_URL=${url}`)).toBe(false)
    }
  })

  it("leaves a plain variable plain until its value changes", () => {
    const current = [{ key: "PUBLIC_KEY", value: "abc", isSecret: false }]
    expect(isSecret("PUBLIC_KEY=abc", current)).toBe(false)
    expect(isSecret("PUBLIC_KEY=def", current)).toBe(true)
  })

  it("accepts the mask of a plain variable that the server hides", () => {
    const current = [
      { key: "DB_PASSWORD", value: SECRET_MASK, isSecret: false },
    ]
    expect(isSecret(`DB_PASSWORD=${SECRET_MASK}`, current)).toBe(false)
  })
})

describe("rows of the key-value editor", () => {
  const newRow = { key: "", value: "", autoSecret: true }

  it("switches a new row by what it holds, until the operator decides", () => {
    let row = editEnvRow(newRow, { key: "DATABASE_URL" })
    expect(row.isSecret).toBe(false)
    row = editEnvRow(row, { value: "postgres://user:hunter2@db/app" })
    expect(row.isSecret).toBe(true)
    row = editEnvRow(setEnvRowSecret(row, false), { key: "DATABASE_PASSWORD" })
    expect(row.isSecret).toBe(false)
    expect(row.value).toBe("postgres://user:hunter2@db/app")
  })

  it("leaves the switch of a stored variable alone", () => {
    const stored = { key: "URL", value: "x", isSecret: false }
    expect(editEnvRow(stored, { value: "a://b:c@d" }).isSecret).toBe(false)
  })

  it("makes a plain variable a secret with the value it has", () => {
    const stored = { key: "URL", value: "a://b:c@d", isSecret: false }
    expect(setEnvRowSecret(stored, true)).toEqual({ ...stored, isSecret: true })
  })

  it("asks for the value of a stored secret before it becomes plain", () => {
    const stored = { key: "TOKEN", value: SECRET_MASK, isSecret: true }
    const plain = setEnvRowSecret(stored, false)
    expect(plain).toEqual({
      key: "TOKEN",
      value: "",
      isSecret: false,
      retype: true,
    })
    expect(setEnvRowSecret(plain, true)).toEqual(stored)
    const typed = editEnvRow(plain, { value: "new" })
    expect(setEnvRowSecret(typed, true).value).toBe("new")
  })
})
