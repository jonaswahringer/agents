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
