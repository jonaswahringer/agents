// The page works without this. It says when an open page is old, keeps what is
// typed, and makes a second tap on a button do nothing.

const main = document.querySelector("main");
const loaded = Date.now();

// The page never changes by itself: what is under a finger must go on to mean
// what the user has looked at.
const look = async () => {
  if (document.visibilityState !== "visible" || Date.now() - loaded < 10_000) return;
  const answer = await fetch("/inbox/now").catch(() => null); // tried again soon
  if (answer?.ok && (await answer.text()) !== main.dataset.state) document.querySelector(".fresh").hidden = false;
};
document.addEventListener("visibilitychange", look);
setInterval(look, 30_000);

// What is typed into one form stays when another one is sent, or the page loads
// again. The browser forgets it with the tab.
let sent;
const boxes = [...document.querySelectorAll("textarea")];
const place = ({ form }) => [form.getAttribute("action"), form.elements.key?.value, form.elements.run?.value].join(" ");
for (const box of boxes) {
  const typed = sessionStorage.getItem(place(box));
  if (!typed) continue;
  sessionStorage.removeItem(place(box));
  box.value = typed;
  box.closest("details")?.setAttribute("open", "");
}
window.addEventListener("pagehide", () => {
  for (const box of boxes) if (box.form !== sent && box.value) sessionStorage.setItem(place(box), box.value);
});

document.addEventListener("submit", (event) => {
  sent = event.target;
  // Later, because a disabled button is not sent along.
  setTimeout(() => document.querySelectorAll("button").forEach((button) => (button.disabled = true)));
});
// The browser can show the old page again when the user goes back.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});
