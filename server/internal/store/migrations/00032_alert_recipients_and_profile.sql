-- +goose Up
-- told lists the channels that took the last alert, so each one hears it once and also hears its end.
-- Rows notified before this column existed count as told everywhere.
ALTER TABLE alert_states ADD COLUMN told TEXT NOT NULL DEFAULT '';
UPDATE alert_states SET told = 'Discord,Slack,Telegram' WHERE notified = 1;
ALTER TABLE domain_certificates ADD COLUMN told TEXT NOT NULL DEFAULT '';
UPDATE domain_certificates SET told = 'Discord,Slack,Telegram' WHERE notified != '';

-- Failed deliveries in a row, for the pause before the next try.
ALTER TABLE notification_failures ADD COLUMN attempts INTEGER NOT NULL DEFAULT 1;

-- Used to be one setting shared by every user. Whose values it holds is unknown, so nobody gets them.
ALTER TABLE users ADD COLUMN handle TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN timezone TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN timezone;
ALTER TABLE users DROP COLUMN handle;
ALTER TABLE notification_failures DROP COLUMN attempts;
ALTER TABLE domain_certificates DROP COLUMN told;
ALTER TABLE alert_states DROP COLUMN told;
