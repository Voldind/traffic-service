WITH legal_totals AS (
    SELECT
        c.id AS consumer_id,
        c.name,
        c.address,
        t.name AS tariff_name,
        COALESCE(SUM(te.bytes_in + te.bytes_out), 0)::BIGINT AS total_bytes,
        ROUND(COALESCE(SUM(te.bytes_in + te.bytes_out), 0)::NUMERIC / 1073741824.0, 4) AS total_gb
    FROM consumers c
    JOIN tariffs t ON t.id = c.tariff_id
    LEFT JOIN traffic_events te
        ON te.consumer_id = c.id
       AND te.event_time >= $1
       AND te.event_time < $2
    WHERE c.consumer_type = 'legal'
    GROUP BY c.id, c.name, c.address, t.name
)
SELECT
    consumer_id,
    name,
    address,
    tariff_name,
    total_gb,
    RANK() OVER (ORDER BY total_bytes DESC, name ASC) AS traffic_rank,
    CASE
        WHEN SUM(total_bytes) OVER () > 0
        THEN ROUND((total_bytes::NUMERIC * 100.0) / SUM(total_bytes) OVER (), 2)
        ELSE 0.00
    END AS share_percent
FROM legal_totals
ORDER BY traffic_rank ASC, name ASC;