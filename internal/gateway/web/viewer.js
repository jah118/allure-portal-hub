const report = document.getElementById("report");
const direct = document.getElementById("direct-report");

function updateDirectLink() {
  try {
    const url = new URL(report.contentWindow.location.href);
    if (url.origin === window.location.origin) direct.href = url.href;
  } catch {
    // Keep the native report URL if the frame is unavailable or cannot be read.
  }
}

report.addEventListener("load", updateDirectLink);
direct.addEventListener("click", updateDirectLink);
direct.addEventListener("auxclick", updateDirectLink);
direct.addEventListener("contextmenu", updateDirectLink);
