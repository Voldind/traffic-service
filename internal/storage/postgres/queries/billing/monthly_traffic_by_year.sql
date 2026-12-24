WITH months AS (
    SELECT generate_series(1, 12) AS month_num
),
events_by_month AS (
    SELECT
        EXTRACT(MONTH FROM te.event_time AT TIME ZONE 'UTC')::INT AS month_num,
        COALESCE(SUM(te.bytes_in + te.bytes_out) FILTER (WHERE c.consumer_type = 'legal'), 0)::BIGINT AS legal_bytes,
        COALESCE(SUM(te.bytes_in + te.bytes_out) FILTER (WHERE c.consumer_type = 'individual'), 0)::BIGINT AS indiv_bytes
    FROM traffic_events te
    JOIN consumers c ON c.id = te.consumer_id
    WHERE te.event_time >= $1
      AND te.event_time < $2
    GROUP BY month_num
)
SELECT
    m.month_num,
    ROUND(COALESCE(e.legal_bytes, 0)::NUMERIC / 1073741824.0, 4) AS legal_gb,
    ROUND(COALESCE(e.indiv_bytes, 0)::NUMERIC / 1073741824.0, 4) AS indiv_gb,
    ROUND((COALESCE(e.legal_bytes, 0) + COALESCE(e.indiv_bytes, 0))::NUMERIC / 1073741824.0, 4) AS total_gb
FROM months m
LEFT JOIN events_by_month e ON e.month_num = m.month_num
ORDER BY m.month_num ASC;