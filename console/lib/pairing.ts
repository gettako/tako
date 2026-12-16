/**
 * Pairing codes for the TAKO mobile app ("Login app").
 *
 * The QR code carries the master node URL as well as the one-time code, so a scan
 * also tells the app which control plane to talk to and the operator never types a
 * URL on a phone keyboard:
 *
 *   tako://pair?url=https%3A%2F%2Ftako.octopy.id&code=7K2M-94QX&exp=2026-12-17T10:04:58Z
 *
 * The mobile client parses exactly this shape (`TakoPairingPayload` in tako-mobile).
 *
 * NOTE: codes are generated in the browser for now. Once `/api/v1/auth/pairing`
 * exists the console should request one from the server instead, so the master node
 * can verify the code it later receives. Nothing here grants access on its own.
 */

/** How long a pairing code stays valid. */
export const PAIRING_TTL_SECONDS = 300

/** Characters that cannot be confused for each other when read off a screen. */
const CODE_ALPHABET = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

const CODE_LENGTH = 8

export interface PairingCode {
  /** Human readable code, grouped as `XXXX-XXXX`. */
  code: string
  /** Master node the code pairs against. */
  masterUrl: string
  /** Moment the code stops being accepted. */
  expiresAt: Date
  /** The `tako://pair` URI encoded into the QR code. */
  uri: string
}

function randomCode(): string {
  const bytes = new Uint8Array(CODE_LENGTH)
  crypto.getRandomValues(bytes)

  const characters = Array.from(
    bytes,
    (byte) => CODE_ALPHABET[byte % CODE_ALPHABET.length]
  ).join("")

  return `${characters.slice(0, 4)}-${characters.slice(4)}`
}

/** Builds the pairing URI for an existing code. */
export function pairingUri(
  masterUrl: string,
  code: string,
  expiresAt: Date
): string {
  const params = new URLSearchParams({
    url: masterUrl,
    code,
    exp: expiresAt.toISOString(),
  })

  return `tako://pair?${params.toString()}`
}

/** Issues a fresh pairing code for [masterUrl]. */
export function createPairingCode(
  masterUrl: string,
  now: Date = new Date()
): PairingCode {
  const code = randomCode()
  const expiresAt = new Date(now.getTime() + PAIRING_TTL_SECONDS * 1000)

  return {
    code,
    masterUrl,
    expiresAt,
    uri: pairingUri(masterUrl, code, expiresAt),
  }
}

/** Formats the seconds left on a code as `m:ss`, clamped at zero. */
export function formatCountdown(secondsLeft: number): string {
  const clamped = Math.max(0, Math.floor(secondsLeft))
  const minutes = Math.floor(clamped / 60)
  const seconds = clamped % 60

  return `${minutes}:${seconds.toString().padStart(2, "0")}`
}

/**
 * Signing in to the console by scanning with an already paired phone.
 *
 * The browser shows a challenge; the app scans it, recognises its own master URL and
 * approves the sign-in:
 *
 *   tako://console-login?url=https%3A%2F%2Ftako.octopy.id&challenge=9f2c…&exp=2026-12-17T10:02:00Z
 *
 * NOTE: the challenge is generated in the browser for now. Once
 * `/api/v1/auth/console-login` exists the console should ask the server for one and poll
 * it; until then nothing is approved and the panel just counts down.
 */

/** How long a console login challenge stays on screen. */
export const CONSOLE_LOGIN_TTL_SECONDS = 120

export interface ConsoleLoginChallenge {
  /** Opaque challenge id the app sends back when it approves. */
  challenge: string
  /** Console the phone is approving a sign-in for. */
  consoleUrl: string
  /** Moment the challenge stops being accepted. */
  expiresAt: Date
  /** The `tako://console-login` URI encoded into the QR code. */
  uri: string
}

/** Issues a fresh console login challenge. */
export function createConsoleLoginChallenge(
  consoleUrl: string,
  now: Date = new Date()
): ConsoleLoginChallenge {
  const bytes = new Uint8Array(16)
  crypto.getRandomValues(bytes)
  const challenge = Array.from(bytes, (byte) =>
    byte.toString(16).padStart(2, "0")
  ).join("")

  const expiresAt = new Date(now.getTime() + CONSOLE_LOGIN_TTL_SECONDS * 1000)
  const params = new URLSearchParams({
    url: consoleUrl,
    challenge,
    exp: expiresAt.toISOString(),
  })

  return {
    challenge,
    consoleUrl,
    expiresAt,
    uri: `tako://console-login?${params.toString()}`,
  }
}
