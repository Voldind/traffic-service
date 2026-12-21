-- 1. Тарифные планы
CREATE TABLE IF NOT EXISTS tariffs (
    id                   UUID PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE,
    consumer_type        TEXT NOT NULL CHECK (consumer_type IN ('individual', 'legal')),
    monthly_limit_gb     NUMERIC(10, 2) NOT NULL CHECK (monthly_limit_gb > 0),
    base_price           NUMERIC(12, 2) NOT NULL CHECK (base_price >= 0),
    overage_price_per_gb NUMERIC(10, 2) NOT NULL CHECK (overage_price_per_gb >= 0),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. Потребители (физ. лица и предприятия)
CREATE TABLE IF NOT EXISTS consumers (
    id            UUID PRIMARY KEY,
    consumer_type TEXT NOT NULL CHECK (consumer_type IN ('individual', 'legal')),
    name          TEXT NOT NULL,
    address       TEXT NOT NULL,
    tariff_id     UUID NOT NULL REFERENCES tariffs(id) ON DELETE RESTRICT,
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_consumers_type ON consumers(consumer_type);

-- 3. События потреблённого трафика (телеметрия)
CREATE TABLE IF NOT EXISTS traffic_events (
    event_id    UUID PRIMARY KEY,
    consumer_id UUID NOT NULL REFERENCES consumers(id) ON DELETE CASCADE,
    event_time  TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    bytes_in    BIGINT NOT NULL CHECK (bytes_in >= 0),
    bytes_out   BIGINT NOT NULL CHECK (bytes_out >= 0),
    source_node TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_traffic_consumer_time ON traffic_events(consumer_id, event_time DESC);

-- 4. Выявленные аномалии
CREATE TABLE IF NOT EXISTS anomalies (
    id           UUID PRIMARY KEY,
    consumer_id  UUID NOT NULL REFERENCES consumers(id) ON DELETE CASCADE,
    event_id     UUID REFERENCES traffic_events(event_id) ON DELETE SET NULL,
    detected_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    anomaly_type TEXT NOT NULL CHECK (anomaly_type IN ('traffic_spike', 'night_legal_activity', 'quota_exceeded')),
    severity     TEXT NOT NULL CHECK (severity IN ('low', 'medium', 'high', 'critical')),
    z_score      DOUBLE PRECISION,
    details      TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'acknowledged', 'resolved'))
);
CREATE INDEX IF NOT EXISTS idx_anomalies_status_time ON anomalies(status, detected_at DESC);

-- 5. Биллинг: выставленные счета за расчётный месяц
CREATE TABLE IF NOT EXISTS invoices (
    id           UUID PRIMARY KEY,
    consumer_id  UUID NOT NULL REFERENCES consumers(id) ON DELETE RESTRICT,
    period_month DATE NOT NULL, -- первое число месяца (YYYY-MM-01)
    total_gb     NUMERIC(12, 4) NOT NULL,
    overage_gb   NUMERIC(12, 4) NOT NULL,
    total_amount NUMERIC(12, 2) NOT NULL,
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (consumer_id, period_month)
);

-- 6. Dead Letter Queue (отклонённые/битые пакеты)
CREATE TABLE IF NOT EXISTS rejected_events (
    id           BIGSERIAL PRIMARY KEY,
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    raw_payload  TEXT NOT NULL,
    error_reason TEXT NOT NULL
);

-- 7. Пользователи веб-панели (закрытый периметр)
CREATE TABLE IF NOT EXISTS users (
    id            UUID PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('admin', 'operator')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);