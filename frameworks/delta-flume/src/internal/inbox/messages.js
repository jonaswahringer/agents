// The page works without this: what it copies can also be selected by hand.

for (const button of document.querySelectorAll("[data-copy]")) {
  const box = document.getElementById(button.dataset.copy);
  button.addEventListener("click", async () => {
    box.select();
    // Browsers have no clipboard for a page without https.
    const copied = navigator.clipboard
      ? await navigator.clipboard.writeText(box.value).then(() => true, () => false)
      : document.execCommand("copy");
    if (copied) button.textContent = "Copied";
  });
}

// The app connects while the user is there, or shortly after.
if (document.querySelector("main[data-waits]")) {
  const look = async () => {
    if (document.visibilityState !== "visible") return;
    const answer = await fetch("/inbox/messages").catch(() => null); // tried again soon
    if (answer?.ok && !(await answer.text()).includes("data-waits")) location.replace("/inbox/messages");
  };
  document.addEventListener("visibilitychange", look);
  setInterval(look, 2_000);
}
