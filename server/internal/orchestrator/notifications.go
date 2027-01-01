package orchestrator

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gettako.dev/tako/internal/security"
)

// NotificationSettings maps platform_settings notification configuration.
type NotificationSettings struct {
	NotificationsEnabled bool   `json:"notificationsEnabled"`
	DiscordWebhook       string `json:"discordWebhook"`
	SlackWebhook         string `json:"slackWebhook"`
	// The console saves these names; accept them so stored settings dispatch.
	WebhookURL       string `json:"webhookUrl"`
	SlackWebhookURL  string `json:"slackWebhookUrl"`
	TelegramBotToken string `json:"telegramBotToken"`
	TelegramChatID   string `json:"telegramChatId"`
	TelegramEnabled  bool   `json:"telegramEnabled"`
	// AlertWebhookURL takes any receiver. With a secret, the body is signed.
	AlertWebhookURL    string `json:"alertWebhookUrl"`
	AlertWebhookSecret string `json:"alertWebhookSecret"`
	EmailRecipients    string `json:"emailRecipients"` // separated by commas
	HeartbeatURL       string `json:"heartbeatUrl"`
}

// HasChannel reports whether there is somewhere to send a message, also when notifications are off. The
// heartbeat is no channel: it carries no message.
func (s NotificationSettings) HasChannel() bool {
	return s.DiscordWebhook != "" || s.WebhookURL != "" || s.SlackWebhook != "" || s.SlackWebhookURL != "" ||
		s.AlertWebhookURL != "" || len(emailRecipients(s.EmailRecipients)) > 0 ||
		s.TelegramEnabled && s.TelegramBotToken != "" && s.TelegramChatID != ""
}

// DeploymentNotificationData encapsulates deployment results for outbound webhooks.
type DeploymentNotificationData struct {
	ServiceName string
	ProjectName string
	CommitHash  string
	Branch      string
	Status      string // "live", "failed", "failed_rolled_back"
	DurationMs  int64
	URL         string
	ErrorMsg    string
}

// notificationConfig returns the stored channels with their secrets decrypted, and false when
// notifications are off.
func (o *Orchestrator) notificationConfig(ctx context.Context) (NotificationSettings, bool, error) {
	var cfg NotificationSettings
	row, err := o.queries.GetSetting(ctx, "platform_settings")
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Value == "") {
		return cfg, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(row.Value), &cfg)
	}
	if err != nil {
		return cfg, false, err
	}

	if cfg.DiscordWebhook == "" {
		cfg.DiscordWebhook = cfg.WebhookURL
	}
	if cfg.SlackWebhook == "" {
		cfg.SlackWebhook = cfg.SlackWebhookURL
	}
	for _, field := range []*string{&cfg.DiscordWebhook, &cfg.SlackWebhook, &cfg.TelegramBotToken, &cfg.AlertWebhookURL, &cfg.AlertWebhookSecret, &cfg.HeartbeatURL} {
		if dec, err := security.Decrypt(*field); err == nil {
			*field = dec
		}
	}
	return cfg, cfg.NotificationsEnabled, nil
}

// SendAlert posts a message to every configured channel that want picks. took lists the channels that
// accepted it, missed the ones to try again: they refused it, or refused the last message so recently
// that they are left alone for now. Both are empty when no channel is configured.
func (o *Orchestrator) SendAlert(ctx context.Context, now time.Time, title, body string, want func(channel string) bool) (took, missed []string, err error) {
	cfg, ok, err := o.notificationConfig(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read the notification channels: %w", err)
	}
	if !ok {
		return nil, nil, nil
	}
	type target struct {
		channel string
		send    func() error
	}
	var targets []target
	client := &http.Client{Timeout: 5 * time.Second}
	post := func(channel, url, secret string, payload any) {
		targets = append(targets, target{channel, func() error { return PostWebhook(ctx, client, url, secret, payload) }})
	}
	if strings.HasPrefix(cfg.DiscordWebhook, "http") {
		post("Discord", cfg.DiscordWebhook, "", map[string]any{"content": "**" + title + "**\n" + body})
	}
	if strings.HasPrefix(cfg.SlackWebhook, "http") {
		post("Slack", cfg.SlackWebhook, "", map[string]any{"text": "*" + title + "*\n" + body})
	}
	if cfg.TelegramEnabled && cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		post("Telegram", "https://api.telegram.org/bot"+cfg.TelegramBotToken+"/sendMessage", "",
			map[string]any{"chat_id": cfg.TelegramChatID, "text": title + "\n" + body})
	}
	if strings.HasPrefix(cfg.AlertWebhookURL, "http") {
		post("Webhook", cfg.AlertWebhookURL, cfg.AlertWebhookSecret,
			map[string]any{"event": "alert", "title": title, "body": body, "sentAt": now.UTC().Format(time.RFC3339)})
	}
	if o.emailIsOn(ctx, cfg) {
		targets = append(targets, target{"Email", func() error { return o.SendEmail(ctx, cfg.EmailRecipients, title, body) }})
	}

	for _, t := range targets {
		if !want(t.channel) {
			continue
		}
		if now.Before(o.retryAt(ctx, t.channel)) {
			missed = append(missed, t.channel)
			continue
		}
		err := t.send()
		o.recordDelivery(ctx, now, t.channel, title, err)
		if err != nil {
			missed = append(missed, t.channel)
		} else {
			took = append(took, t.channel)
		}
	}
	return took, missed, nil
}

const maxRetryPause = 30 * time.Minute

// retryAt is when a channel that failed may be tried again: a minute after the first failure, twice
// as long after each further one.
func (o *Orchestrator) retryAt(ctx context.Context, channel string) time.Time {
	var failedAt string
	var attempts int
	err := o.db.QueryRowContext(ctx, "SELECT failed_at, attempts FROM notification_failures WHERE channel = ?", channel).Scan(&failedAt, &attempts)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("[orchestrator] could not read the failed deliveries of %s: %v", channel, err)
		}
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, failedAt)
	if err != nil {
		return time.Time{}
	}
	return at.Add(min(time.Minute<<min(max(attempts-1, 0), 10), maxRetryPause))
}

// NotificationFailure is the last delivery a channel refused.
type NotificationFailure struct {
	Channel  string `json:"channel"`
	Title    string `json:"title"`
	Error    string `json:"error"`
	FailedAt string `json:"failedAt"`
}

// NotificationFailures lists the channels whose latest delivery failed.
func (o *Orchestrator) NotificationFailures(ctx context.Context) ([]NotificationFailure, error) {
	rows, err := o.db.QueryContext(ctx, "SELECT channel, title, error, failed_at FROM notification_failures ORDER BY channel")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []NotificationFailure{}
	for rows.Next() {
		var f NotificationFailure
		if err := rows.Scan(&f.Channel, &f.Title, &f.Error, &f.FailedAt); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// recordDelivery keeps a failed delivery until the channel works again.
func (o *Orchestrator) recordDelivery(ctx context.Context, now time.Time, channel, title string, cause error) {
	if o.db == nil {
		return
	}
	var err error
	if cause == nil {
		_, err = o.db.ExecContext(ctx, "DELETE FROM notification_failures WHERE channel = ?", channel)
	} else {
		log.Printf("[orchestrator] %s did not take %q: %v", channel, title, cause)
		_, err = o.db.ExecContext(ctx, `
			INSERT INTO notification_failures (channel, title, error, failed_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(channel) DO UPDATE SET title = excluded.title, error = excluded.error, failed_at = excluded.failed_at,
				attempts = attempts + 1`,
			channel, title, cause.Error(), now.UTC().Format(time.RFC3339))
	}
	if err != nil {
		log.Printf("[orchestrator] could not record the delivery to %s: %v", channel, err)
	}
}

func postAlert(ctx context.Context, client *http.Client, target string, payload any) error {
	return PostWebhook(ctx, client, target, "", payload)
}

// PostWebhook posts payload as JSON. With a secret, X-Tako-Signature holds "sha256=" and the
// HMAC-SHA256 of the body in hex.
func PostWebhook(ctx context.Context, client *http.Client, target, secret string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(raw)
		req.Header.Set("X-Tako-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	return send(client, req)
}

// SendHeartbeat calls the heartbeat URL, if there is one. It does not depend on the channels being on.
func (o *Orchestrator) SendHeartbeat(ctx context.Context, now time.Time) error {
	cfg, _, err := o.notificationConfig(ctx)
	if err != nil {
		return fmt.Errorf("read the heartbeat URL: %w", err)
	}
	if !strings.HasPrefix(cfg.HeartbeatURL, "http") {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.HeartbeatURL, nil)
	if err != nil {
		return errors.New("invalid heartbeat URL")
	}
	o.recordDelivery(ctx, now, "Heartbeat URL", "Heartbeat", send(&http.Client{Timeout: 5 * time.Second}, req))
	return nil
}

func send(client *http.Client, req *http.Request) error {
	resp, err := client.Do(req)
	if err != nil {
		// The error repeats the URL, which holds the webhook's secret.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// DispatchDeploymentNotification sends rich automated status notifications to every configured channel.
func (o *Orchestrator) DispatchDeploymentNotification(ctx context.Context, data DeploymentNotificationData) {
	cfg, ok, err := o.notificationConfig(ctx)
	if err != nil {
		log.Printf("[orchestrator] deployment notification for %s: read the notification channels: %v", data.ServiceName, err)
	}
	if !ok {
		return
	}

	client := &http.Client{Timeout: 5 * time.Second}

	deliver := func(channel string, send func() error) {
		// The deployment's own context may end before the channel answers.
		o.recordDelivery(context.WithoutCancel(ctx), time.Now(), channel, "Deployment of "+data.ServiceName, send())
	}

	// 1. Discord Webhook
	if cfg.DiscordWebhook != "" && strings.HasPrefix(cfg.DiscordWebhook, "http") {
		go deliver("Discord", func() error { return sendDiscordNotification(client, cfg.DiscordWebhook, data) })
	}

	// 2. Slack Webhook
	if cfg.SlackWebhook != "" && strings.HasPrefix(cfg.SlackWebhook, "http") {
		go deliver("Slack", func() error { return sendSlackNotification(client, cfg.SlackWebhook, data) })
	}

	// 3. Telegram Bot
	if cfg.TelegramEnabled && cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		go deliver("Telegram", func() error {
			return sendTelegramNotification(client, cfg.TelegramBotToken, cfg.TelegramChatID, data)
		})
	}

	if strings.HasPrefix(cfg.AlertWebhookURL, "http") {
		go deliver("Webhook", func() error {
			return PostWebhook(context.Background(), client, cfg.AlertWebhookURL, cfg.AlertWebhookSecret, map[string]any{
				"event": "deployment", "title": "Deployment of " + data.ServiceName, "sentAt": time.Now().UTC().Format(time.RFC3339),
				"service": data.ServiceName, "status": data.Status, "branch": data.Branch, "commit": data.CommitHash,
				"durationMs": data.DurationMs, "url": data.URL, "error": data.ErrorMsg,
			})
		})
	}

	if o.emailIsOn(ctx, cfg) {
		go deliver("Email", func() error {
			subject, body := deploymentEmail(data)
			return o.SendEmail(context.Background(), cfg.EmailRecipients, subject, body)
		})
	}
}

func sendDiscordNotification(client *http.Client, webhookURL string, data DeploymentNotificationData) error {
	color := 3066993 // Emerald green
	statusText := "Deployment Succeeded 🚀"
	if data.Status != "live" {
		color = 15158332 // Crimson red
		statusText = "Deployment Failed ⚠️"
	}

	fields := []map[string]any{
		{"name": "Service", "value": data.ServiceName, "inline": true},
		{"name": "Status", "value": strings.ToUpper(data.Status), "inline": true},
	}
	if data.Branch != "" {
		fields = append(fields, map[string]any{"name": "Branch", "value": data.Branch, "inline": true})
	}
	if data.CommitHash != "" {
		prefix := data.CommitHash
		if len(prefix) > 7 {
			prefix = prefix[:7]
		}
		fields = append(fields, map[string]any{"name": "Commit", "value": "`" + prefix + "`", "inline": true})
	}
	if data.DurationMs > 0 {
		fields = append(fields, map[string]any{"name": "Duration", "value": fmt.Sprintf("%.2fs", float64(data.DurationMs)/1000.0), "inline": true})
	}
	if data.URL != "" {
		fields = append(fields, map[string]any{"name": "Preview / Live URL", "value": data.URL, "inline": false})
	}
	if data.ErrorMsg != "" {
		cleanErr := data.ErrorMsg
		if len(cleanErr) > 500 {
			cleanErr = cleanErr[:500] + "..."
		}
		fields = append(fields, map[string]any{"name": "Error Trace", "value": "```\n" + cleanErr + "\n```", "inline": false})
	}

	return postAlert(context.Background(), client, webhookURL, map[string]any{
		"content": fmt.Sprintf("🐙 **Takō Platform Alert**: %s on service **%s**", statusText, data.ServiceName),
		"embeds": []map[string]any{
			{
				"title":     fmt.Sprintf("%s — %s", data.ServiceName, statusText),
				"color":     color,
				"fields":    fields,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		},
	})
}

func sendSlackNotification(client *http.Client, webhookURL string, data DeploymentNotificationData) error {
	emoji := "🚀"
	statusText := "Succeeded"
	if data.Status != "live" {
		emoji = "🚨"
		statusText = "Failed"
	}

	branchStr := ""
	if data.Branch != "" {
		branchStr = fmt.Sprintf(", Branch: `%s`", data.Branch)
	}
	commitStr := ""
	if data.CommitHash != "" {
		prefix := data.CommitHash
		if len(prefix) > 7 {
			prefix = prefix[:7]
		}
		commitStr = fmt.Sprintf(", Commit: `%s`", prefix)
	}

	text := fmt.Sprintf("%s *Takō Deployment %s*: Service `%s`%s%s (Status: `%s`)",
		emoji, statusText, data.ServiceName, branchStr, commitStr, data.Status)
	if data.URL != "" {
		text += fmt.Sprintf("\nLive URL: %s", data.URL)
	}
	if data.ErrorMsg != "" {
		cleanErr := data.ErrorMsg
		if len(cleanErr) > 400 {
			cleanErr = cleanErr[:400] + "..."
		}
		text += fmt.Sprintf("\nError: ```%s```", cleanErr)
	}

	return postAlert(context.Background(), client, webhookURL, map[string]any{"text": text})
}

func sendTelegramNotification(client *http.Client, token, chatID string, data DeploymentNotificationData) error {
	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	statusText := "SUCCESS 🚀"
	if data.Status != "live" {
		statusText = "FAILED ⚠️"
	}

	text := fmt.Sprintf("🐙 *Takō Deployment %s*\n\n*Service:* `%s`\n*Status:* `%s`",
		statusText, data.ServiceName, data.Status)
	if data.Branch != "" {
		text += fmt.Sprintf("\n*Branch:* `%s`", data.Branch)
	}
	if data.CommitHash != "" {
		prefix := data.CommitHash
		if len(prefix) > 7 {
			prefix = prefix[:7]
		}
		text += fmt.Sprintf("\n*Commit:* `%s`", prefix)
	}
	if data.URL != "" {
		text += fmt.Sprintf("\n*URL:* %s", data.URL)
	}
	if data.ErrorMsg != "" {
		cleanErr := data.ErrorMsg
		if len(cleanErr) > 300 {
			cleanErr = cleanErr[:300] + "..."
		}
		text += fmt.Sprintf("\n*Error:* `%s`", cleanErr)
	}

	return postAlert(context.Background(), client, apiURL, map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "Markdown",
	})
}
