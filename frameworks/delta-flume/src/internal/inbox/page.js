// The page works without this. It only keeps an open page up to date, and makes
// a second tap on a button do nothing.

const loaded = Date.now();

// Nothing that the user is in the middle of may be lost.
const busy = () =>
  document.querySelector("article details[open], .notice, button:disabled") !== null ||
  [...document.querySelectorAll("textarea")].some((field) => field.value !== "" || field === document.activeElement);

const refresh = () => {
  if (document.visibilityState === "visible" && Date.now() - loaded > 10_000 && !busy()) location.reload();
};
document.addEventListener("visibilitychange", refresh);
setInterval(refresh, 30_000);

document.addEventListener("submit", () => {
  // Later, because a disabled button is not sent along.
  setTimeout(() => document.querySelectorAll("button").forEach((button) => (button.disabled = true)));
});
// The browser can show the old page again when the user goes back.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});
