SELECT
    (SELECT COUNT(*) FROM consumers) AS consumers_count,
    (SELECT COUNT(*) FROM traffic_events) AS events_count,
    (SELECT COUNT(*) FROM anomalies WHERE status = 'open') AS open_anomalies_count,
    (SELECT COUNT(*) FROM invoices) AS invoices_count,
    (SELECT ROUND(COALESCE(SUM(bytes_in + bytes_out), 0)::NUMERIC / 1073741824.0, 2) FROM traffic_events) AS total_traffic_gb,
    (SELECT COUNT(*) FROM rejected_events) AS rejected_count;