INSERT INTO invoices (id, consumer_id, period_month, total_gb, overage_gb, total_amount)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, consumer_id, period_month, total_gb, overage_gb, total_amount, generated_at;