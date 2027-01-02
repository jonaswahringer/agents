---
outputs:
  <kind>: needs_decision
---

# <Name> vessel

<!-- Copy to vessels/<type>@1.md. When its agents need the web, add "reads_web: true" at the top: they can then search and read any public page, so let them hand in only what does no harm when a page has misled them. The agent gets this file with every unit, so write only what it or the trigger needs. Small wording fixes go into the same file. When the rules change, copy it to the next version, such as <type>@2.md, so instances move over one at a time. -->

## Purpose

<!-- Why does this vessel exist? Write what stays true for decades. -->

## Policy

### Unit

<!-- What is one piece of work? What is its key, and what does its message say? The same key with the same message is dropped; a new message goes to the same agent. -->

### Priority

<!-- Fill in only the last column. All vessels share one queue, so the levels mean the same in each. When something has a deadline, its trigger fires when it is time to act. -->

What does it cost if this waits? The trigger decides by this table:

| Priority | If it waits | Here, for example |
|---|---|---|
| critical | it costs more every hour | |
| high | it costs something within days, or someone is stuck | |
| normal | someone wants it, but it can wait | |
| low | nobody would notice for a month | |

### Verify

<!-- Which checks come before a human looks, cheapest first: static analysis and tests, a runtime check, a review agent? delta-flume runs the check of the instance file and starts the review agent itself. That one reads this file too, so say what it should look for. -->

### Output

<!-- What does the vessel produce, when, and what must each output tell its reader? List every kind under outputs at the top too. needs_decision: the unit waits until a human accepts it or turns it down. not_needed: it is only there to be read, or is easy to undo. -->
