import { apiPost } from "@/lib/api"

/** Checks the text of an editor by the rules of its save. Rejects with the mistake and its line. */
export const checkYaml = (body: {
  kind: "compose" | "traefik"
  content: string
  name?: string
}) => apiPost<{ valid: boolean }>("/yaml/check", body)
