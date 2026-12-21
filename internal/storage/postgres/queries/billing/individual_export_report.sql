SELECT
    c.id,
    c.name,
    c.address,
    t.name AS tariff_name,
    ROUND(COALESCE(SUM(te.bytes_in + te.bytes_out), 0)::NUMERIC / 1073741824.0, 4) AS total_gb
FROM consumers c
JOIN tariffs t ON t.id = c.tariff_id
LEFT JOIN traffic_events te
    ON te.consumer_id = c.id
   AND te.event_time >= $1
   AND te.event_time < $2
WHERE c.consumer_type = 'individual'
GROUP BY c.id, c.name, c.address, t.name
ORDER BY c.name ASC;