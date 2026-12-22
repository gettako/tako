-- +goose Up
-- Where each alert rule stands for each node, service or snapshot it watches.
CREATE TABLE IF NOT EXISTS alert_states (
    rule TEXT NOT NULL,
    target TEXT NOT NULL,
    target_name TEXT NOT NULL,
    bad INTEGER NOT NULL DEFAULT 0,          -- consecutive samples that crossed the threshold
    good INTEGER NOT NULL DEFAULT 0,         -- consecutive samples that did not
    since TEXT NOT NULL DEFAULT '',          -- first of the bad samples
    firing INTEGER NOT NULL DEFAULT 0,
    fired_at TEXT NOT NULL DEFAULT '',       -- last time it started firing
    notified INTEGER NOT NULL DEFAULT 0,     -- the current firing was sent, so its end is sent too
    notified_at TEXT NOT NULL DEFAULT '',    -- last time a firing was sent, for the cooldown
    PRIMARY KEY (rule, target)
);

-- The last failed delivery per channel, removed once a delivery works again.
CREATE TABLE IF NOT EXISTS notification_failures (
    channel TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    error TEXT NOT NULL,
    failed_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS notification_failures;
DROP TABLE IF EXISTS alert_states;
