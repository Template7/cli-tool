// Google's answer is in the URL fragment, which the browser doesn't send: hand it to the CLI.
const answer = location.hash.slice(1);
history.replaceState(null, "", "/"); // keep the token out of the history
fetch("/answer", {
  method: "POST",
  headers: { "Content-Type": "application/x-www-form-urlencoded" },
  body: answer,
})
  .then((r) => r.text())
  .catch(() => "The CLI is no longer waiting. Run the login again.")
  .then((text) => { document.getElementById("status").textContent = text; });
