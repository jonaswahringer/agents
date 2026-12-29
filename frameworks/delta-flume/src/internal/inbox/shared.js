// The pages work without this. It shows on every one of them that something is
// under way.

// The button that was used turns into a spinner until the next page is there,
// and a second tap does nothing.
document.addEventListener("submit", ({ submitter }) => {
  submitter?.setAttribute("aria-busy", "true");
  submitter?.append(document.getElementById("spinner").content.cloneNode(true));
  // Later, because a disabled button is not sent along.
  setTimeout(() => document.querySelectorAll("button").forEach((button) => (button.disabled = true)));
});
// The browser can show the old page again when the user goes back.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});

// A page that waits for something the user does elsewhere looks whether it still
// has to, and loads again only when it does not.
if (document.querySelector("main[data-waits]")) {
  const look = async () => {
    if (document.visibilityState !== "visible") return;
    const answer = await fetch(location.pathname).catch(() => null); // tried again soon
    if (!answer || answer.status >= 500) return;
    const page = new DOMParser().parseFromString(await answer.text(), "text/html");
    if (!page.querySelector("main[data-waits]")) location.replace(location.pathname);
  };
  document.addEventListener("visibilitychange", look);
  setInterval(look, 2_000);
}
