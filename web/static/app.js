document.querySelectorAll("form[data-once]").forEach((form) => {
  form.addEventListener("submit", (event) => {
    if (form.dataset.pending === "1") {
      event.preventDefault();
      return;
    }
    form.dataset.pending = "1";
    const button = form.querySelector("button[type='submit']");
    if (button) {
      button.disabled = true;
    }
  });
});

const scopeSelect = document.querySelector('select[name="scope"]');
const ttlSelect = document.querySelector('select[name="ttl"]');
if (scopeSelect && ttlSelect) {
  const week = ttlSelect.querySelector('option[value="168h"]');
  scopeSelect.addEventListener("change", () => {
    const apply = scopeSelect.value === "apply";
    if (week) {
      week.disabled = apply;
    }
    if (apply) {
      ttlSelect.value = "1h";
    }
  });
}

document.querySelectorAll("[data-copy]").forEach((button) => {
  button.addEventListener("click", async () => {
    const value = button.getAttribute("data-copy") || "";
    try {
      await navigator.clipboard.writeText(value);
      const previous = button.textContent;
      button.textContent = "Copied";
      window.setTimeout(() => {
        button.textContent = previous;
      }, 1600);
    } catch {
      button.textContent = "Copy failed";
    }
  });
});
