(async function () {
    const monthlyCanvas = document.getElementById("monthlyChart");
    const shareCanvas = document.getElementById("shareChart");
    if (!monthlyCanvas || !shareCanvas) return;

    try {
        const resp = await fetch("/api/stats");
        if (!resp.ok) return;
        const data = await resp.json();

        drawBarChart(monthlyCanvas, data.months || [], data.monthly_totals || []);
        drawPieChart(shareCanvas, data.individuals_gb || 0, data.legal_gb || 0);
    } catch (e) {
        console.error("Failed to load stats:", e);
    }

    function drawBarChart(canvas, labels, values) {
        const ctx = canvas.getContext("2d");
        const w = canvas.width;
        const h = canvas.height;
        const pad = 36;
        ctx.clearRect(0, 0, w, h);

        const maxVal = Math.max(...values, 1);
        const barW = (w - pad * 2) / values.length;

        ctx.font = "12px sans-serif";
        ctx.textAlign = "center";

        values.forEach((v, i) => {
            const barH = ((h - pad * 2) * v) / maxVal;
            const x = pad + i * barW + 6;
            const y = h - pad - barH;

            ctx.fillStyle = "#2563eb";
            ctx.fillRect(x, y, Math.max(barW - 12, 8), barH);

            ctx.fillStyle = "#374151";
            ctx.fillText(labels[i] || "", x + (barW - 12) / 2, h - 12);
            if (v > 0) {
                ctx.fillText(v.toFixed(0), x + (barW - 12) / 2, y - 5);
            }
        });
    }

    function drawPieChart(canvas, indGB, legalGB) {
        const ctx = canvas.getContext("2d");
        const w = canvas.width;
        const h = canvas.height;
        ctx.clearRect(0, 0, w, h);

        const total = indGB + legalGB;
        const cx = w / 2;
        const cy = h / 2 - 15;
        const r = Math.min(w, h) / 2 - 40;

        if (total <= 0) {
            ctx.fillStyle = "#6b7280";
            ctx.textAlign = "center";
            ctx.font = "14px sans-serif";
            ctx.fillText("Нет данных", cx, cy);
            return;
        }

        const indAngle = (indGB / total) * Math.PI * 2;

        ctx.beginPath();
        ctx.moveTo(cx, cy);
        ctx.arc(cx, cy, r, 0, indAngle);
        ctx.closePath();
        ctx.fillStyle = "#10b981";
        ctx.fill();

        ctx.beginPath();
        ctx.moveTo(cx, cy);
        ctx.arc(cx, cy, r, indAngle, Math.PI * 2);
        ctx.closePath();
        ctx.fillStyle = "#2563eb";
        ctx.fill();

        ctx.font = "12px sans-serif";
        ctx.textAlign = "left";
        ctx.fillStyle = "#10b981";
        ctx.fillRect(20, h - 28, 12, 12);
        ctx.fillStyle = "#1f2937";
        ctx.fillText(`Физ.: ${indGB.toFixed(1)} Гб`, 38, h - 18);

        ctx.fillStyle = "#2563eb";
        ctx.fillRect(165, h - 28, 12, 12);
        ctx.fillStyle = "#1f2937";
        ctx.fillText(`Юр.: ${legalGB.toFixed(1)} Гб`, 183, h - 18);
    }
})();