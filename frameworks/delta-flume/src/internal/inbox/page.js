// The page works without this. It says when an open page is old, and makes a
// second tap on a button do nothing.

const main = document.querySelector("main");
const loaded = Date.now();

// The page never changes by itself while there is something to decide: a button
// must go on to mean what the user has looked at.
const look = async () => {
  if (document.visibilityState !== "visible" || Date.now() - loaded < 10_000) return;
  const answer = await fetch("/inbox/now").catch(() => null); // tried again soon
  if (!answer?.ok || (await answer.text()) === main.dataset.state) return;
  if (document.querySelector("article, .notice")) document.querySelector(".fresh").hidden = false;
  else location.reload();
};
document.addEventListener("visibilitychange", look);
setInterval(look, 30_000);

document.addEventListener("submit", () => {
  // Later, because a disabled button is not sent along.
  setTimeout(() => document.querySelectorAll("button").forEach((button) => (button.disabled = true)));
});
// The browser can show the old page again when the user goes back.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});
