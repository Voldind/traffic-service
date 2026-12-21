SELECT
    c.id,
    t.id,
    t.name,
    t.consumer_type,
    t.monthly_limit_gb,
    t.base_price,
    t.overage_price_per_gb,
    COALESCE(SUM(te.bytes_in + te.bytes_out), 0)::BIGINT AS total_bytes
FROM consumers c
JOIN tariffs t ON t.id = c.tariff_id
LEFT JOIN traffic_events te
    ON te.consumer_id = c.id
   AND te.event_time >= $1
   AND te.event_time < $2
WHERE c.is_active = true
GROUP BY c.id, t.id, t.name, t.consumer_type, t.monthly_limit_gb, t.base_price, t.overage_price_per_gb
ORDER BY c.id ASC;