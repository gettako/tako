// oxlint-disable-next-line no-control-regex
const CODES = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g

/** Removes the colors and other control sequences that a program prints for a terminal. */
export function stripTerminalCodes(text: string): string {
  return text.replace(CODES, "")
}
