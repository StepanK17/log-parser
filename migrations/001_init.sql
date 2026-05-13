CREATE TABLE IF NOT EXISTS logs (
    id BIGSERIAL PRIMARY KEY,
    source_path TEXT NOT NULL,
    status TEXT NOT NULL,
    error TEXT,
    nodes_count INTEGER NOT NULL DEFAULT 0,
    ports_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    parsed_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS nodes (
    id BIGSERIAL PRIMARY KEY,
    log_id BIGINT NOT NULL REFERENCES logs(id) ON DELETE CASCADE,
    node_guid TEXT NOT NULL,
    node_desc TEXT NOT NULL,
    node_type INTEGER NOT NULL,
    num_ports INTEGER NOT NULL,
    class_version INTEGER NOT NULL,
    base_version INTEGER NOT NULL,
    system_image_guid TEXT NOT NULL,
    port_guid TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (log_id, node_guid)
);

CREATE TABLE IF NOT EXISTS ports (
    id BIGSERIAL PRIMARY KEY,
    log_id BIGINT NOT NULL REFERENCES logs(id) ON DELETE CASCADE,
    node_id BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    node_guid TEXT NOT NULL,
    port_guid TEXT NOT NULL,
    port_num INTEGER NOT NULL,
    raw JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS nodes_info (
    id BIGSERIAL PRIMARY KEY,
    log_id BIGINT NOT NULL REFERENCES logs(id) ON DELETE CASCADE,
    node_id BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    node_guid TEXT NOT NULL,
    serial_number TEXT,
    part_number TEXT,
    revision TEXT,
    product_name TEXT,
    switch_raw JSONB NOT NULL DEFAULT '{}'::jsonb,
    sharp_raw JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (log_id, node_id)
);

CREATE INDEX IF NOT EXISTS idx_nodes_log_id ON nodes(log_id);
CREATE INDEX IF NOT EXISTS idx_ports_log_id ON ports(log_id);
CREATE INDEX IF NOT EXISTS idx_ports_node_id ON ports(node_id);
CREATE INDEX IF NOT EXISTS idx_nodes_info_node_id ON nodes_info(node_id);
