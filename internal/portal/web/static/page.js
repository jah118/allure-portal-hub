document.addEventListener("submit", (event) => {
  const message = event.target.dataset.confirm;
  if (message && !window.confirm(message)) event.preventDefault();
});

for (const switcher of document.querySelectorAll("[data-project-switcher]")) {
  const search = switcher.querySelector("[data-project-search]");
  const options = [...switcher.querySelectorAll("[data-project-option]")];
  const empty = switcher.querySelector("[data-project-empty]");
  search.hidden = false;
  search.addEventListener("input", () => {
    const query = search.value.trim().toLowerCase();
    for (const option of options) option.hidden = !option.textContent.toLowerCase().includes(query);
    empty.hidden = options.some((option) => !option.hidden);
  });
  switcher.addEventListener("keydown", (event) => {
    if (event.key === "Escape") {
      event.preventDefault();
      switcher.open = false;
      switcher.querySelector("summary").focus();
    }
  });
}

for (const button of document.querySelectorAll("[data-copy]")) {
  const source = button.parentElement.querySelector("pre, textarea");
  button.hidden = false;
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(source.textContent);
    } catch {
      // Without HTTPS there is no clipboard API, but the browser can still copy a selection.
      if (source.select) source.select();
      else window.getSelection().selectAllChildren(source);
      if (!document.execCommand("copy")) return;
    }
    button.textContent = "Copied";
    setTimeout(() => (button.textContent = "Copy"), 2000);
  });
}

const latestError = document.getElementById("latest-error");
if (latestError?.open) {
  latestError.close();
  latestError.showModal();
}

document.addEventListener("click", async (event) => {
  const link = event.target.closest("a[data-latest]");
  if (
    !link ||
    event.defaultPrevented ||
    event.button !== 0 ||
    event.ctrlKey ||
    event.metaKey ||
    event.shiftKey ||
    event.altKey
  )
    return;
  event.preventDefault();
  let message;
  try {
    const response = await fetch(link.dataset.latest, { headers: { Accept: "application/json" } });
    const result = await response.json();
    if (response.ok && result.url) {
      window.location.assign(result.url);
      return;
    }
    message = result.error;
  } catch {
    message = "Could not open the latest report. Please try again.";
  }
  latestError.querySelector("p").textContent =
    message || "Could not open the latest report. Please try again.";
  latestError.showModal();
});

for (const card of document.querySelectorAll("[data-deleting]")) {
  const checkDeletion = async () => {
    try {
      const response = await fetch(`/api/v1/projects/${encodeURIComponent(card.dataset.deleting)}`);
      if (response.status === 404) {
        card.remove();
        return;
      }
    } catch {
      // Keep the pending card and retry after a temporary connection failure.
    }
    setTimeout(checkDeletion, 3000);
  };
  setTimeout(checkDeletion, 3000);
}
