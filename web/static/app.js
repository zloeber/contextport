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

async function copyText(value) {
  if (navigator.clipboard && window.isSecureContext) {
    await navigator.clipboard.writeText(value);
    return;
  }
  const area = document.createElement("textarea");
  area.value = value;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.left = "-9999px";
  document.body.appendChild(area);
  area.select();
  const ok = document.execCommand("copy");
  area.remove();
  if (!ok) {
    throw new Error("copy failed");
  }
}

document.querySelectorAll("[data-copy], [data-copy-from]").forEach((button) => {
  button.addEventListener("click", async () => {
    const from = button.getAttribute("data-copy-from");
    const source = from ? document.getElementById(from) : null;
    const value = source ? source.textContent : (button.getAttribute("data-copy") || "");
    const previous = button.textContent;
    try {
      await copyText(value);
      button.textContent = "Copied";
    } catch {
      button.textContent = "Copy failed";
    }
    window.setTimeout(() => {
      button.textContent = previous;
    }, 1600);
  });
});
