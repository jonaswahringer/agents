---
outputs:
  route: needs_decision
---

# Triage vessel

## Purpose

Find the right vessel for whatever comes in without one, so that nothing gets lost and nobody has to know the vessels to hand in an idea.

## Policy

### Unit

One idea, as its author wrote it.

- **Key:** `triage/<project>/<instance>/<subject>`. delta-flume makes the subject from the first words.
- **Message:** the idea, word for word.

### Priority

Ideas come in as normal, because someone waits to see where theirs goes. For the work itself, the priority table of the vessel it goes to decides, and not how urgent the idea sounds.

### Work

1. Understand what its author wants. Look into the project when that helps, but do not start the work.
2. Compare it with what each vessel instance covers and leaves alone.
3. Propose one piece of work, or several when the idea holds several that do not depend on each other. Don't make up what the author did not say: a vessel's agent can look into it, or ask.

- **Subject:** a word or two that name the thing, such as `readme-typos`. When there may be work on the same thing already, a subject that fits both is better, because the work then stays in one place.
- **Message:** say what should happen and why, and quote the author where the wording matters. The vessel's agent sees nothing else.
- **A question** is work for a research vessel, if there is one.

### When no vessel fits

Propose nothing. Ask the author, and say in the question what comes closest and why it does not fit. They can pick a vessel, leave the idea there for later, or drop it.

### When it comes back

The author wants another route. Earlier proposals that were not accepted are gone, so propose again everything that should still stand.

### Output

- **A route:** the key, the priority and the message of the work. Its author accepts it, turns it down, or says what should be different.
