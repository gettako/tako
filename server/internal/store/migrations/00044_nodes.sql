-- +goose Up

CREATE TABLE nodes (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    ip_address TEXT NOT NULL,
    public_ip TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'worker',
    status TEXT NOT NULL DEFAULT 'offline',
    cpu_total_cores INTEGER NOT NULL DEFAULT 0,
    memory_total_mb INTEGER NOT NULL DEFAULT 0,
    disk_total_gb REAL NOT NULL DEFAULT 0,
    cpu_percent REAL NOT NULL DEFAULT 0,
    memory_used_mb INTEGER NOT NULL DEFAULT 0,
    disk_used_gb REAL NOT NULL DEFAULT 0,
    network_rx_kbps REAL NOT NULL DEFAULT 0,
    network_tx_kbps REAL NOT NULL DEFAULT 0,
    docker_version TEXT NOT NULL DEFAULT '',
    os TEXT NOT NULL DEFAULT '',
    kernel_version TEXT NOT NULL DEFAULT '',
    uptime TEXT NOT NULL DEFAULT '',
    last_heartbeat DATETIME,
    enroll_token TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    cert_serial TEXT NOT NULL DEFAULT '',
    ingress_status TEXT NOT NULL DEFAULT 'active',
    agent_commit TEXT NOT NULL DEFAULT '',
    agent_channel TEXT NOT NULL DEFAULT '',
    agent_build_time TEXT NOT NULL DEFAULT '',
    latitude REAL,
    longitude REAL,
    location_city TEXT NOT NULL DEFAULT '',
    location_country TEXT NOT NULL DEFAULT '',
    location_source TEXT NOT NULL DEFAULT 'auto',
    draining INTEGER NOT NULL DEFAULT 0,
    cert_previous TEXT NOT NULL DEFAULT '',
    hostname TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_nodes_status ON nodes(status);

-- +goose Down
DROP TABLE nodes;
