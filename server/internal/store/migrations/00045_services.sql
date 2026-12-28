-- +goose Up

CREATE TABLE services (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE RESTRICT,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    type TEXT NOT NULL DEFAULT 'app',
    status TEXT NOT NULL DEFAULT 'stopped',
    repository TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT 'main',
    commit_hash TEXT NOT NULL DEFAULT '',
    dockerfile TEXT NOT NULL DEFAULT 'Dockerfile',
    build_command TEXT NOT NULL DEFAULT '',
    compose_file TEXT NOT NULL DEFAULT '',
    image TEXT NOT NULL DEFAULT '',
    database_type TEXT NOT NULL DEFAULT '',
    database_version TEXT NOT NULL DEFAULT '',
    connection_string TEXT NOT NULL DEFAULT '',
    ports TEXT NOT NULL DEFAULT '[]',
    replicas INTEGER NOT NULL DEFAULT 1,
    cpu_limit REAL NOT NULL DEFAULT 1.0,
    memory_limit_mb INTEGER NOT NULL DEFAULT 512,
    publish_to_host INTEGER NOT NULL DEFAULT 1,
    swap_limit_mb INTEGER NOT NULL DEFAULT 0,
    auto_scaling_enabled INTEGER NOT NULL DEFAULT 0,
    min_replicas INTEGER NOT NULL DEFAULT 1,
    max_replicas INTEGER NOT NULL DEFAULT 5,
    target_cpu_percent REAL NOT NULL DEFAULT 80.0,
    auto_rollback_enabled INTEGER NOT NULL DEFAULT 1,
    auto_scaling_metric TEXT NOT NULL DEFAULT 'cpu',
    target_memory_percent REAL NOT NULL DEFAULT 80.0,
    scale_down_cpu_percent REAL NOT NULL DEFAULT 25.0,
    cooldown_seconds INTEGER NOT NULL DEFAULT 60,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    maintenance_mode INTEGER NOT NULL DEFAULT 0,
    health_check_path TEXT NOT NULL DEFAULT '/',
    health_check_port INTEGER NOT NULL DEFAULT 0,
    health_check_interval INTEGER NOT NULL DEFAULT 10,
    health_check_timeout INTEGER NOT NULL DEFAULT 5,
    health_check_retries INTEGER NOT NULL DEFAULT 3,
    health_check_initial_delay INTEGER NOT NULL DEFAULT 10,
    registry_id TEXT NOT NULL DEFAULT '',
    volumes TEXT NOT NULL DEFAULT '[]',
    port_mappings TEXT NOT NULL DEFAULT '[]',
    watch_paths TEXT NOT NULL DEFAULT '[]',
    trigger_type TEXT NOT NULL DEFAULT 'push',
    tag_pattern TEXT NOT NULL DEFAULT '',
    routes_pending INTEGER NOT NULL DEFAULT 0,
    UNIQUE(project_id, slug)
);

CREATE INDEX idx_services_project_id ON services(project_id);
CREATE INDEX idx_services_node_id ON services(node_id);

-- +goose Down
DROP TABLE services;
