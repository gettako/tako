import { useId, useState } from "react"
import { Field, FieldLabel } from "@/components/ui/field"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import {
  generateSnapshotKey,
  getSnapshotEncryption,
  setSnapshotEncryption,
} from "@/services/settings.service"

const encryptionKey = ["settings", "snapshots", "encryption"] as const

export function SnapshotEncryptionPanel() {
  const client = useQueryClient()
  const query = useQuery({
    queryKey: encryptionKey,
    queryFn: getSnapshotEncryption,
  })
  const generate = useMutation({ mutationFn: generateSnapshotKey, gcTime: 0 })
  const save = useMutation({
    mutationFn: setSnapshotEncryption,
    onSuccess: (value) => client.setQueryData(encryptionKey, value),
  })
  const [savedKey, setSavedKey] = useState(false)
  const [copied, setCopied] = useState(false)
  const keyInput = useId()
  const savedKeyInput = useId()
  const enabled = Boolean(query.data?.recipient)
  const pending = generate.isPending || save.isPending
  const key = generate.data

  function clearKey() {
    generate.reset()
    setSavedKey(false)
    setCopied(false)
  }

  async function disableEncryption() {
    if (
      await confirmAction({
        title: "Turn off snapshot encryption?",
        description:
          "New snapshots will be readable without a key. Keep your old keys for existing encrypted snapshots.",
        label: "Turn off encryption",
        destructive: true,
      })
    ) {
      save.mutate("")
    }
  }

  return (
    <section
      aria-label="Snapshot encryption"
      className="space-y-3 border-t border-border pt-4"
    >
      <div>
        <h3 className="text-sm font-medium">Snapshot encryption</h3>
        <p className="mt-1 text-xs text-muted-foreground">
          {query.data
            ? enabled
              ? "On for new cluster snapshots, including scheduled ones."
              : "Off. Turn it on to encrypt new cluster snapshots on the server and in S3."
            : query.isPending
              ? "Loading encryption settings…"
              : null}
        </p>
      </div>
      <LoadError what="snapshot encryption settings" query={query} />
      {key ? (
        <div className="space-y-3">
          <p className="text-xs text-muted-foreground">
            Save this private key outside the cluster. If you lose it, snapshots
            encrypted with it cannot be restored.
            {enabled && " Keep your old key for earlier snapshots."}
          </p>
          <Field>
            <FieldLabel htmlFor={keyInput} className="text-xs">
              Private key
            </FieldLabel>
            <div className="flex flex-wrap items-center gap-2">
              <Input
                id={keyInput}
                readOnly
                value={key.identity}
                autoComplete="off"
                spellCheck={false}
                className="min-w-0 flex-1 font-mono"
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={async () =>
                  setCopied(await copyToClipboard(key.identity))
                }
              >
                {copied ? "Key copied" : "Copy key"}
              </Button>
            </div>
          </Field>
          <div className="flex items-center gap-2 text-xs">
            <Checkbox
              id={savedKeyInput}
              checked={savedKey}
              onChange={(event) => setSavedKey(event.target.checked)}
            />
            <label htmlFor={savedKeyInput}>
              I saved this key outside the cluster
            </label>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              disabled={!savedKey || pending}
              onClick={() =>
                save.mutate(key.recipient, { onSuccess: clearKey })
              }
            >
              {enabled ? "Use new key" : "Turn on encryption"}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={pending}
              onClick={() => {
                clearKey()
                save.reset()
              }}
            >
              Cancel
            </Button>
          </div>
        </div>
      ) : (
        query.data && (
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={pending}
              onClick={() => {
                save.reset()
                generate.mutate()
              }}
            >
              {enabled ? "Generate replacement key" : "Generate private key"}
            </Button>
            {enabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={pending}
                onClick={disableEncryption}
              >
                Turn off encryption
              </Button>
            )}
          </div>
        )
      )}
      {(generate.error || save.error) && (
        <p role="alert" className="text-xs text-destructive">
          {generate.error
            ? failureMessage("generate a key", generate.error)
            : failureMessage("save encryption settings", save.error)}
        </p>
      )}
    </section>
  )
}
