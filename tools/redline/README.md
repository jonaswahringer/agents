# Redline

Edit an HTML page while you read it, or ask an agent about it and accept or reject the edits it suggests.

```sh
redline add report.html      # the page can now be edited by whoever opens it
redline chat report.html     # opens it with an agent, at http://127.0.0.1:4870/
```

Needs Node 22, and `chat` a signed-in `claude` command. `agents update` installs `redline`; from a checkout, run `tools/redline/redline`. The [skill](../../skills/jonasw/redline/SKILL.md) tells agents when to use it and how to apply your edits.

## Edit a page

`add` puts one script into the page, about 50 KB (16 KB compressed). There is no server: the page works from a file, and reads normally without JavaScript. Running `add` again updates it.

The page opens for reading, with only a faint pencil at the bottom left. A dot on it means there are edits that aren't saved.

- **One sentence, at any time:** double-click it, change it where it stands, then press Enter or click elsewhere. Esc cancels. List items and table cells work the same way. Double-tapping does not work on an iPhone yet; use the pencil there.
- **Switch between reading and editing:** the pencil and **Done**, or the `e` key. The page stays where it is.
- **Edit mode, mouse or touch:** point at a part, or tap it, for **Edit** and **×**. **Box** selects the callout or figure around it. Hiding a heading hides its section.
- **Edit mode, keyboard:** ↑ ↓ choose a part, ← its box, Enter edits, Delete hides or restores, `o` brings the original text back, `z` undoes, Esc ends. In the text field, ⌘/Ctrl+Enter keeps and Esc cancels.
- **Text** is `**bold**`, `*italic*`, `` `code` ``, `[link](https://…)`. Lists have one line per item, tables one line per row with `|` between cells.
- **Copy edits** copies a readable list for your agent.
- **Save file** writes the page with your changes in it. Chrome and Edge overwrite a file you choose; elsewhere you get a download.

**Before you save**, edits stay in that browser. Inside T3 Code a page has no storage, so they are gone when it reloads, and the page tells you to save.

**A saved file still contains hidden parts and original texts**, so they can be restored. Have your agent delete them before you pass it on.

What you type or paste is only ever turned into elements one by one, never read as HTML. Links other than `http`, `https`, `mailto` and relative ones stay text.

## Ask an agent

Ctrl-C ends the chat, together with a question that is still running.

| Option | |
| --- | --- |
| `--port 4870` | Drafts in the browser belong to the port, so keep it. |
| `--model haiku` | Any name `claude --model` takes. |
| `--agent fake` | A stand-in that uses no model, to try the page. |
| `--allow-scripts` | Also run the page's own scripts, such as charts. Only for pages you trust: such a script can ask the agent too. |

An accepted edit is the same as one you type: undo it, copy it, or save it. The server never writes to the page, and the chat isn't part of a saved file.

### From another computer

The chat listens on 127.0.0.1 only and has no login, so don't put it behind a proxy. For now it works from another computer through SSH, with the same port on both sides:

```sh
ssh -L 4870:127.0.0.1:4870 <the machine redline runs on>
```

A page published through comms can't use it: comms forbids published pages to connect anywhere.

### What keeps it safe

The report may come from anyone, so its text is material and never an instruction. That is not left to the prompt:

- **The agent has no tools.** `claude` runs in an empty folder without tools, MCP servers, settings, skills or your instructions. It names its tools when it starts; if there are any, it is stopped.
- **It can only suggest.** The server passes on an answer and edits to blocks the report has, nothing else. The page shows both as text, and an accepted edit takes the same path as one you type.
- **Only this page can ask.** Requests need this server's own address as `Host` and `Origin`. Other sites, other ports, local files and sandboxed frames are refused, and no page may put this one in a frame.
- **Scripts in the report don't run**, except Redline's own and the glossary of html-communication, which are known by their hash.
- **It uses your subscription.** API keys are removed from its environment. One question at a time, two minutes at most.

What you send is the visible part of the report with your edits, the question, and the last eight exchanges. What you hid, what the page itself hides and closed `<details>` are left out. The model can still be wrong, or be led by hostile text to a wrong answer or a bad suggestion, so read a suggestion before you accept it.

### Another agent

An agent is one file in `agents/` that exports `createAgent({ model })` and returns `{ ask({ system, prompt, schema }, signal) }`. `ask` resolves to an object that follows the schema, and stops its work when the signal is aborted. An error message for the reader is an `AgentError`. Add its name to the check in `redline.mjs`. It must not give the model tools.

## Tests

```sh
bun test tools/redline     # CHROME picks the browser; without one the browser tests are skipped
```

They use the stand-in agent and a stand-in `claude`, so no model is called.
