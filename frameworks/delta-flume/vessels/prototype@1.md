---
outputs:
  report: needs_decision
---

# Prototype vessel

## Purpose

Try an idea out while changing it is still cheap, so that only what has proven itself gets built.

## Policy

### Unit

One question that trying answers better than reading, such as "How should this screen look?" or "Is this fast enough on a phone?". A question that sources can answer belongs to a research vessel.

- **Key:** `prototype/<project>/<instance>/<subject>`, for example `prototype/tiro/design/empty-inbox`. The subject names the idea, so a wish for changes reaches the same agent.
- **Message:** the question, what is decided already, and what would make the idea a success.

### Priority

What does it cost if this waits? The trigger decides by this table:

| Priority | If it waits | Here, for example |
|---|---|---|
| critical | it costs more every hour | rare: a way out of an outage that has to be tried first |
| high | it costs something within days, or someone is stuck | agreed work waits for the answer |
| normal | someone wants it, but it can wait | an idea a human wants to see |
| low | nobody would notice for a month | an idea for later |

### Work

- **Fix first what success means,** before you build: for a design, what people must be able to do; for a technique, what you measure and the number that counts as good enough. Afterwards it does not change.
- **Try two to four approaches that really differ,** and compare them with what the project does today. Shades of one approach count as one.
- **Throwaway code.** Skip polish, and take only the shortcuts that cannot change the answer. Nothing goes into the project.
- **Real material,** such as the project's own colours, texts and components, and data as messy as the real one. Never personal data.
- **A failed idea is an answer.** Report it like one that worked.

### Verify

Cheapest first:

1. Everything in the report works when it is opened on its own, on a phone and on a computer, in light and dark (d).
2. Every number was measured, can be measured again from what the report says, and names the machine it comes from (d).
3. A review agent, which delta-flume starts, looks for a fair chance for each approach, an obvious one that is missing, and claims that nothing shows (s).

### Output

- **A report**, on which a human decides: accept the recommendation, ask for changes, or turn the idea down. It starts with the question, the answer in one or two sentences, and how sure you are. Then it shows the approaches side by side: a design as something to tap through, a technique with its numbers. The end says what you could not try, and what an implement vessel would have to know to build it, with the code that matters, because nobody keeps the rest.
