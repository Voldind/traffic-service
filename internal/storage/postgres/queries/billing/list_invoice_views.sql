SELECT
    i.id,
    i.consumer_id,
    i.period_month,
    i.total_gb,
    i.overage_gb,
    i.total_amount,
    i.generated_at,
    c.name,
    c.consumer_type,
    t.name
FROM invoices i
JOIN consumers c ON c.id = i.consumer_id
JOIN tariffs t ON t.id = c.tariff_id
ORDER BY i.period_month DESC, i.total_amount DESC, c.name ASC
LIMIT $1;