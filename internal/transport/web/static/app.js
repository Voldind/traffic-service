(function () {
  // 1. Модальное подтверждение удаления (data-confirm на <form>).
  const confirmDialog = document.getElementById("confirm-dialog");
  const confirmMessage = document.getElementById("confirm-message");
  const confirmOk = document.getElementById("confirm-ok");
  const confirmCancel = document.getElementById("confirm-cancel");
  let pendingForm = null;

  if (confirmDialog && confirmMessage && confirmOk && confirmCancel) {
    document.addEventListener("submit", (e) => {
      const form = e.target;
      if (!(form instanceof HTMLFormElement)) return;
      const msg = form.dataset.confirm;
      if (!msg || form.dataset.confirmed === "1") {
        delete form.dataset.confirmed;
        return;
      }
      e.preventDefault();
      pendingForm = form;
      confirmMessage.textContent = msg;
      confirmDialog.showModal();
    });

    confirmOk.addEventListener("click", () => {
      if (!pendingForm) return;
      const form = pendingForm;
      pendingForm = null;
      confirmDialog.close();
      form.dataset.confirmed = "1";
      form.requestSubmit();
    });

    confirmCancel.addEventListener("click", () => {
      pendingForm = null;
      confirmDialog.close();
    });

    confirmDialog.addEventListener("click", (e) => {
      if (e.target === confirmDialog) {
        pendingForm = null;
        confirmDialog.close();
      }
    });
  }

  document.addEventListener("click", (e) => {
    const closeBtn = e.target.closest("[data-modal-close]");
    if (closeBtn) {
      const dlg = closeBtn.closest("dialog");
      if (dlg) dlg.close();
    }
  });

  // 3. Живой поиск, лимит строк и счётчик для таблиц.
  function initTableWidget(widget) {
    const table = widget.querySelector("table");
    const tbody = table && table.tBodies[0];
    if (!tbody) return;

    const searchInput = widget.querySelector("[data-table-search]");
    const limitSelect = widget.querySelector("[data-table-limit]");
    const countEl = widget.querySelector("[data-table-count]");

    const apply = () => {
      const q = (searchInput ? searchInput.value : "").trim().toLowerCase();
      const limit = limitSelect ? parseInt(limitSelect.value, 10) : 0;
      const rows = Array.from(tbody.rows).filter((r) => !r.dataset.emptyRow);

      let matched = 0;
      let shown = 0;

      rows.forEach((row) => {
        const text = row.textContent.toLowerCase();
        const isMatch = q === "" || text.includes(q);
        if (!isMatch) {
          row.hidden = true;
          return;
        }
        matched++;
        if (limit > 0 && shown >= limit) {
          row.hidden = true;
        } else {
          row.hidden = false;
          shown++;
        }
      });

      if (countEl) {
        countEl.textContent =
          rows.length === 0
            ? "Записей: 0"
            : `Показано ${shown} из ${matched}` + (matched !== rows.length ? ` (всего ${rows.length})` : "");
      }
    };

    if (searchInput) searchInput.addEventListener("input", apply);
    if (limitSelect) limitSelect.addEventListener("change", apply);
    widget._refreshTable = apply;
    apply();
  }

  // 4. Высота сегментов столбчатой диаграммы без inline style в HTML-шаблонах.
  document.querySelectorAll("[data-height]").forEach((el) => {
    el.style.height = el.dataset.height + "%";
  });
})();