"use client"

import * as React from "react"
import {
  BellIcon,
  ChatTextIcon,
  CheckIcon,
  EnvelopeSimpleIcon,
  FloppyDiskIcon,
  PaperPlaneTiltIcon,
} from "@phosphor-icons/react"
import { z } from "zod"

import { AlertRulesSection } from "@/components/settings/alert-rules-section"
import { MailServerDialog } from "@/components/settings/mail-server-dialog"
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
import { useMailServer } from "@/hooks/use-mail-server"
import { useZodForm } from "@/hooks/use-zod-form"
import { failureMessage } from "@/lib/failure"
import { isAdminRole } from "@/lib/roles"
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
    emailRecipients: z
      .string()
      .trim()
      .refine(
        (value) =>
          value
            .split(/[,;\s]+/)
            .filter(Boolean)
            .every((address) => z.email().safeParse(address).success),
        "Enter email addresses, separated by commas."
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
  const { currentUser, settings, updateSettings, testNotifications } =
    usePlatformData()
  const mail = useMailServer(isAdminRole(currentUser.role)).data
  const [isMailOpen, setMailOpen] = React.useState(false)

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
  const [emailRecipients, setEmailRecipients] = React.useState(
    settings.emailRecipients || ""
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
        emailRecipients: emailRecipients.trim(),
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
      emailRecipients,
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
        emailRecipients: emailRecipients.trim(),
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
          title="Notification channels"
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
                  <CheckIcon className="text-emerald-500" />
                  <span>Test Alert Sent</span>
                </>
              ) : (
                <>
                  <PaperPlaneTiltIcon />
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
                  Global notification dispatch
                </span>
                <p className="text-xs text-muted-foreground">
                  Turn every message on or off for all channels.
                </p>
              </div>
              <Checkbox
                aria-label="Global notification dispatch"
                checked={notificationsEnabled}
                onChange={(e) => setNotificationsEnabled(e.target.checked)}
              />
            </div>

            {/* Channels Grid */}
            <div className="space-y-4 pt-1">
              <h3 className="tk-label text-muted-foreground">
                Connected alert channels
              </h3>

              {/* Discord Webhook */}
              <Field data-invalid={Boolean(errors.discordWebhook)}>
                <FieldLabel className="flex items-center gap-1.5 text-xs">
                  <ChatTextIcon className="size-3.5 text-primary" />
                  <span>Discord webhook URL</span>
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
                  <span>Slack incoming webhook URL</span>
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
                      <span>Telegram bot</span>
                    </span>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      Send messages to a Telegram chat or channel.
                    </p>
                  </div>
                  <Checkbox
                    aria-label="Telegram bot"
                    checked={telegramEnabled}
                    onChange={(e) => setTelegramEnabled(e.target.checked)}
                    disabled={!notificationsEnabled}
                  />
                </div>

                {telegramEnabled && (
                  <div className="grid grid-cols-1 gap-3 pt-1 sm:grid-cols-2">
                    <Field data-invalid={Boolean(errors.telegramBotToken)}>
                      <FieldLabel className="text-xs">Bot API token</FieldLabel>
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
                        Chat / channel ID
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
                    Signing secret (optional)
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

              <Field
                data-invalid={Boolean(errors.emailRecipients)}
                className="border-t border-border pt-3"
              >
                <FieldLabel htmlFor="email-recipients" className="text-xs">
                  Email addresses
                </FieldLabel>
                <div className="flex flex-col gap-2 sm:flex-row">
                  <Input
                    id="email-recipients"
                    placeholder="ops@example.com, me@example.com"
                    value={emailRecipients}
                    onChange={(e) => {
                      setEmailRecipients(e.target.value)
                      clearError("emailRecipients")
                    }}
                    autoCapitalize="none"
                    spellCheck={false}
                    disabled={!notificationsEnabled}
                    aria-invalid={Boolean(errors.emailRecipients)}
                    aria-describedby="email-recipients-error"
                    className="font-mono"
                  />
                  {mail && (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => setMailOpen(true)}
                    >
                      <EnvelopeSimpleIcon />
                      Mail Server
                    </Button>
                  )}
                </div>
                <FieldError id="email-recipients-error" className="text-xs">
                  {errors.emailRecipients ||
                    (emailRecipients.trim() && mail && !mail.host
                      ? "Nothing is sent by email until you set a mail server."
                      : undefined)}
                </FieldError>
              </Field>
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
              <Button type="submit" disabled={isSaving}>
                {saved ? (
                  <>
                    <CheckIcon className="text-emerald-500" />
                    <span>Notification Settings Saved</span>
                  </>
                ) : (
                  <>
                    <FloppyDiskIcon />
                    <span>Save Notification Settings</span>
                  </>
                )}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </div>

      {/* Outside the form: its submit would also submit this one. */}
      {isMailOpen && mail && (
        <MailServerDialog mail={mail} onClose={() => setMailOpen(false)} />
      )}

      <AlertRulesSection
        notificationsEnabled={settings.notificationsEnabled ?? false}
      />
    </div>
  )
}
