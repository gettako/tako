import { describe, expect, it } from "bun:test"

import { creationOptionsFromJson, requestOptionsFromJson } from "@/lib/webauthn"

const bytes = (buffer: BufferSource) =>
  Array.from(
    new Uint8Array(
      buffer instanceof ArrayBuffer
        ? buffer
        : (buffer as ArrayBufferView).buffer
    )
  )

describe("creationOptionsFromJson", () => {
  const json = {
    rp: { name: "Tako", id: "tako.example.com" },
    challenge: "AAEC_w",
    user: { id: "dXNyLWJvYg", name: "bob@example.com", displayName: "Bob" },
    pubKeyCredParams: [{ type: "public-key" as const, alg: -7 }],
    excludeCredentials: [{ type: "public-key" as const, id: "AQID" }],
    authenticatorSelection: { residentKey: "required" as const },
  }

  it("decodes the challenge, user id and excluded credentials to bytes", () => {
    const out = creationOptionsFromJson(json)
    expect(bytes(out.challenge)).toEqual([0, 1, 2, 255])
    expect(new TextDecoder().decode(out.user.id as ArrayBuffer)).toBe("usr-bob")
    expect(bytes(out.excludeCredentials![0].id)).toEqual([1, 2, 3])
  })

  it("does not add an authenticator attachment, so password managers are offered", () => {
    const out = creationOptionsFromJson(json)
    expect(out.authenticatorSelection).toEqual({ residentKey: "required" })
    expect(out.authenticatorSelection?.authenticatorAttachment).toBeUndefined()
  })
})

describe("requestOptionsFromJson", () => {
  it("decodes the challenge and leaves the allow list empty for a discoverable login", () => {
    const out = requestOptionsFromJson({
      challenge: "AAEC_w",
      rpId: "tako.example.com",
    })
    expect(bytes(out.challenge)).toEqual([0, 1, 2, 255])
    expect(out.allowCredentials).toBeUndefined()
  })
})
