"use client"

import * as React from "react"
import {
  BellIcon,
  ChatTextIcon,
  CheckIcon,
  FloppyDiskIcon,
  PaperPlaneTiltIcon,
} from "@phosphor-icons/react"
import { z } from "zod"

import { AlertRulesSection } from "@/components/settings/alert-rules-section"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useZodForm } from "@/hooks/use-zod-form"
import { failureMessage } from "@/lib/failure"
import { isHttpUrl } from "@/lib/validation"

const notificationsSchema = z
  .object({
    notificationsEnabled: z.boolean(),
    telegramEnabled: z.boolean(),
    discordWebhook: z
      .string()
      .trim()
      .refine(
        (value) => !value || isHttpUrl(value),
        "Enter a valid Discord webhook URL."
      ),
    slackWebhook: z
      .string()
      .trim()
      .refine(
        (value) => !value || isHttpUrl(value),
        "Enter a valid Slack webhook URL."
      ),
    telegramBotToken: z.string().trim(),
    telegramChatId: z.string().trim(),
    alertWebhookUrl: z
      .string()
      .trim()
      .refine(
        (value) => !value || isHttpUrl(value),
        "Enter a valid webhook URL."
      ),
    heartbeatUrl: z
      .string()
      .trim()
      .refine(
        (value) => !value || isHttpUrl(value),
        "Enter a valid heartbeat URL."
      ),
  })
  .superRefine((values, context) => {
    if (!values.notificationsEnabled) return

    if (values.telegramEnabled) {
      if (!values.telegramBotToken) {
        context.addIssue({
          code: "custom",
          path: ["telegramBotToken"],
          message: "Bot API token is required.",
        })
      }
      if (!values.telegramChatId) {
        context.addIssue({
          code: "custom",
          path: ["telegramChatId"],
          message: "Chat or channel ID is required.",
        })
      }
    }
  })

export function NotificationsPanel() {
  const { settings, updateSettings, testNotifications } = usePlatformData()

  const [notificationsEnabled, setNotificationsEnabled] = React.useState(
    settings.notificationsEnabled ?? true
  )
  const [discordWebhook, setDiscordWebhook] = React.useState(
    settings.webhookUrl || ""
  )
  const [slackWebhook, setSlackWebhook] = React.useState(
    settings.slackWebhookUrl?.includes("XXXXX")
      ? ""
      : settings.slackWebhookUrl || ""
  )
  const [telegramEnabled, setTelegramEnabled] = React.useState(
    settings.telegramEnabled ?? false
  )
  const [telegramBotToken, setTelegramBotToken] = React.useState(
    settings.telegramBotToken || ""
  )
  const [telegramChatId, setTelegramChatId] = React.useState(
    settings.telegramChatId || ""
  )
  const [alertWebhookUrl, setAlertWebhookUrl] = React.useState(
    settings.alertWebhookUrl || ""
  )
  const [alertWebhookSecret, setAlertWebhookSecret] = React.useState(
    settings.alertWebhookSecret || ""
  )
  const [heartbeatUrl, setHeartbeatUrl] = React.useState(
    settings.heartbeatUrl || ""
  )
  const { errors, validate, clearError } = useZodForm(notificationsSchema)

  const [testStatus, setTestStatus] = React.useState<string | null>(null)
  const [testError, setTestError] = React.useState("")
  const [saved, setSaved] = React.useState(false)
  const [isSaving, setIsSaving] = React.useState(false)
  const [saveError, setSaveError] = React.useState("")

  const handleSendTestAlert = async () => {
    setTestStatus("testing")
    setTestError("")
    try {
      const res = await testNotifications({
        webhookUrl: discordWebhook.trim(),
        slackWebhookUrl: slackWebhook.trim(),
        alertWebhookUrl: alertWebhookUrl.trim(),
        alertWebhookSecret: alertWebhookSecret.trim(),
        ...(telegramEnabled
          ? {
              telegramBotToken: telegramBotToken.trim(),
              telegramChatId: telegramChatId.trim(),
            }
          : {}),
      })
      if (res.ok) {
        setTestStatus("success")
      } else {
        setTestStatus("error")
        setTestError(res.error || "The test alert was not delivered.")
      }
    } catch {
      setTestStatus("error")
      setTestError("The test alert was not delivered.")
    } finally {
      setTimeout(() => setTestStatus(null), 3000)
    }
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    const valid = validate({
      notificationsEnabled,
      telegramEnabled,
      discordWebhook,
      slackWebhook,
      telegramBotToken,
      telegramChatId,
      alertWebhookUrl,
      heartbeatUrl,
    })
    if (!valid) return

    setSaveError("")
    setIsSaving(true)
    try {
      await updateSettings({
        notificationsEnabled,
        webhookUrl: discordWebhook.trim(),
        slackWebhookUrl: slackWebhook.trim(),
        telegramEnabled,
        telegramBotToken: telegramBotToken.trim(),
        telegramChatId: telegramChatId.trim(),
        alertWebhookUrl: alertWebhookUrl.trim(),
        alertWebhookSecret: alertWebhookSecret.trim(),
        heartbeatUrl: heartbeatUrl.trim(),
      })
      setSaved(true)
      setTimeout(() => setSaved(false), 2000)
    } catch (err) {
      setSaveError(failureMessage("save the settings", err))
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <div className="space-y-6">
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={BellIcon}
          title="Notification Channels"
          description="Send deployment results and alerts."
          action={
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleSendTestAlert}
              disabled={testStatus === "testing" || !notificationsEnabled}
            >
              {testStatus === "testing" ? (
                <span>Sending Alert...</span>
              ) : testStatus === "success" ? (
                <>
                  <CheckIcon className="size-3.5 text-emerald-500" />
                  <span>Test alert sent</span>
                </>
              ) : (
                <>
                  <PaperPlaneTiltIcon className="size-3.5" />
                  <span>Send Test Alert</span>
                </>
              )}
            </Button>
          }
        />

        {testError && (
          <p role="alert" className="text-xs text-destructive">
            {testError}
          </p>
        )}

        <form onSubmit={handleSave} noValidate className="space-y-5">
          <FieldGroup className="gap-4">
            {/* Global Dispatch Switch */}
            <div className="flex items-center justify-between">
              <div>
                <span className="block text-xs font-semibold text-foreground">
                  Global Notification Dispatch
                </span>
                <p className="text-xs text-muted-foreground">
                  Turn every message on or off for all channels.
                </p>
              </div>
              <Checkbox
                aria-label="Global Notification Dispatch"
                checked={notificationsEnabled}
                onChange={(e) => setNotificationsEnabled(e.target.checked)}
              />
            </div>

            {/* Channels Grid */}
            <div className="space-y-4 pt-1">
              <h3 className="tk-label text-muted-foreground">
                Connected Alert Channels
              </h3>

              {/* Discord Webhook */}
              <Field data-invalid={Boolean(errors.discordWebhook)}>
                <FieldLabel className="flex items-center gap-1.5 text-xs">
                  <ChatTextIcon className="size-3.5 text-primary" />
                  <span>Discord Webhook URL</span>
                </FieldLabel>
                <Input
                  placeholder="https://discord.com/api/webhooks/..."
                  value={discordWebhook}
                  onChange={(e) => {
                    setDiscordWebhook(e.target.value)
                    clearError("discordWebhook")
                  }}
                  disabled={!notificationsEnabled}
                  aria-invalid={Boolean(errors.discordWebhook)}
                  aria-describedby={
                    errors.discordWebhook ? "discord-webhook-error" : undefined
                  }
                  className="font-mono"
                />
                <FieldError id="discord-webhook-error" className="text-xs">
                  {errors.discordWebhook}
                </FieldError>
              </Field>

              {/* Slack Webhook */}
              <Field data-invalid={Boolean(errors.slackWebhook)}>
                <FieldLabel className="flex items-center gap-1.5 text-xs">
                  <ChatTextIcon className="size-3.5 text-primary" />
                  <span>Slack Incoming Webhook URL</span>
                </FieldLabel>
                <Input
                  placeholder="https://hooks.slack.com/services/..."
                  value={slackWebhook}
                  onChange={(e) => {
                    setSlackWebhook(e.target.value)
                    clearError("slackWebhook")
                  }}
                  disabled={!notificationsEnabled}
                  aria-invalid={Boolean(errors.slackWebhook)}
                  aria-describedby={
                    errors.slackWebhook ? "slack-webhook-error" : undefined
                  }
                  className="font-mono"
                />
                <FieldError id="slack-webhook-error" className="text-xs">
                  {errors.slackWebhook}
                </FieldError>
              </Field>

              {/* Telegram Bot */}
              <div className="space-y-3 border-t border-border pt-3">
                <div className="flex items-center justify-between">
                  <div>
                    <span className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
                      <PaperPlaneTiltIcon className="size-3 text-primary" />
                      <span>Telegram Bot</span>
                    </span>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      Send messages to a Telegram chat or channel.
                    </p>
                  </div>
                  <Checkbox
                    aria-label="Telegram Bot"
                    checked={telegramEnabled}
                    onChange={(e) => setTelegramEnabled(e.target.checked)}
                    disabled={!notificationsEnabled}
                  />
                </div>

                {telegramEnabled && (
                  <div className="grid grid-cols-1 gap-3 pt-1 sm:grid-cols-2">
                    <Field data-invalid={Boolean(errors.telegramBotToken)}>
                      <FieldLabel className="text-xs">Bot API Token</FieldLabel>
                      <Input
                        type="password"
                        placeholder="1234567890:ABCdef..."
                        value={telegramBotToken}
                        onChange={(e) => {
                          setTelegramBotToken(e.target.value)
                          clearError("telegramBotToken")
                        }}
                        aria-invalid={Boolean(errors.telegramBotToken)}
                        aria-describedby={
                          errors.telegramBotToken
                            ? "telegram-bot-token-error"
                            : undefined
                        }
                        className="font-mono"
                      />
                      <FieldError
                        id="telegram-bot-token-error"
                        className="text-xs"
                      >
                        {errors.telegramBotToken}
                      </FieldError>
                    </Field>
                    <Field data-invalid={Boolean(errors.telegramChatId)}>
                      <FieldLabel className="text-xs">
                        Chat / Channel ID
                      </FieldLabel>
                      <Input
                        placeholder="-1001234567890"
                        value={telegramChatId}
                        onChange={(e) => {
                          setTelegramChatId(e.target.value)
                          clearError("telegramChatId")
                        }}
                        aria-invalid={Boolean(errors.telegramChatId)}
                        aria-describedby={
                          errors.telegramChatId
                            ? "telegram-chat-id-error"
                            : undefined
                        }
                        className="font-mono"
                      />
                      <FieldError
                        id="telegram-chat-id-error"
                        className="text-xs"
                      >
                        {errors.telegramChatId}
                      </FieldError>
                    </Field>
                  </div>
                )}
              </div>

              <div className="grid grid-cols-1 gap-3 border-t border-border pt-3 sm:grid-cols-2">
                <Field data-invalid={Boolean(errors.alertWebhookUrl)}>
                  <FieldLabel htmlFor="alert-webhook-url" className="text-xs">
                    Webhook URL
                  </FieldLabel>
                  <Input
                    id="alert-webhook-url"
                    placeholder="https://example.com/tako"
                    value={alertWebhookUrl}
                    onChange={(e) => {
                      setAlertWebhookUrl(e.target.value)
                      clearError("alertWebhookUrl")
                    }}
                    disabled={!notificationsEnabled}
                    aria-invalid={Boolean(errors.alertWebhookUrl)}
                    aria-describedby={
                      errors.alertWebhookUrl
                        ? "alert-webhook-url-error"
                        : undefined
                    }
                    className="font-mono"
                  />
                  <FieldError id="alert-webhook-url-error" className="text-xs">
                    {errors.alertWebhookUrl}
                  </FieldError>
                </Field>
                <Field>
                  <FieldLabel
                    htmlFor="alert-webhook-secret"
                    className="text-xs"
                  >
                    Signing Secret (optional)
                  </FieldLabel>
                  <Input
                    id="alert-webhook-secret"
                    type="password"
                    autoComplete="off"
                    value={alertWebhookSecret}
                    onChange={(e) => setAlertWebhookSecret(e.target.value)}
                    disabled={!notificationsEnabled}
                    className="font-mono"
                  />
                </Field>
              </div>
            </div>

            <Field
              data-invalid={Boolean(errors.heartbeatUrl)}
              className="border-t border-border pt-3"
            >
              <FieldLabel htmlFor="heartbeat-url" className="text-xs">
                Heartbeat URL
              </FieldLabel>
              <p
                id="heartbeat-url-hint"
                className="text-xs text-muted-foreground"
              >
                Tako calls it every minute. Let a monitoring service outside
                this cluster warn you when the calls stop.
              </p>
              <Input
                id="heartbeat-url"
                placeholder="https://example.com/ping/..."
                value={heartbeatUrl}
                onChange={(e) => {
                  setHeartbeatUrl(e.target.value)
                  clearError("heartbeatUrl")
                }}
                aria-invalid={Boolean(errors.heartbeatUrl)}
                aria-describedby={
                  errors.heartbeatUrl
                    ? "heartbeat-url-hint heartbeat-url-error"
                    : "heartbeat-url-hint"
                }
                className="font-mono"
              />
              <FieldError id="heartbeat-url-error" className="text-xs">
                {errors.heartbeatUrl}
              </FieldError>
            </Field>

            {saveError && (
              <p role="alert" className="text-xs text-destructive">
                {saveError}
              </p>
            )}

            <div className="flex justify-end border-t border-border pt-3">
              <Button type="submit" size="sm" disabled={isSaving}>
                {saved ? (
                  <>
                    <CheckIcon className="size-3.5 text-emerald-500" />
                    <span>Notification Settings Saved</span>
                  </>
                ) : (
                  <>
                    <FloppyDiskIcon className="size-3.5" />
                    <span>Save Notification Settings</span>
                  </>
                )}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </div>

      <AlertRulesSection
        notificationsEnabled={settings.notificationsEnabled ?? false}
      />
    </div>
  )
}
