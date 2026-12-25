"""Markdown report of the backlog."""


def render(snapshot, source):
    lines = ["# Furnace work", "", source + " PR readiness is a recorded assessment; recheck current CI and branch state before merging.", ""]
    for current in snapshot:
        result = current["result"]
        lines += ["## " + current["title"], "", "Status: " + current["status"] + (" (not sent yet)" if current.get("waiting_to_send") else "") + " | ID: " + current["id"],
                  "Repository: " + (current["repo"] or "not assigned"), "Done when: " + (current["done_when"] or "not defined")]
        for label, field in (("Result", "summary"), ("Changes", "changes"), ("PR", "pr"), ("Checks", "checks"),
                             ("Missing", "missing"), ("Merge assessment", "merge"), ("Next action", "next_action"),
                             ("Branch", "branch"), ("Worktree", "worktree"), ("Full report", "report")):
            if result.get(field):
                lines.append(label + ": " + result[field])
        if current["run_id"]:
            run = next((run for run in current["runs"] if run["id"] == current["run_id"]), None)
            if run and run["resume_job"]:
                lines.append("Continuation: " + run["resume_job"] + " in " + run["resume_state"])
        lines.append("")
    return "\n".join(lines)
