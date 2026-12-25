# Docchat

Ask an agent about an HTML report while you read it. It answers from the report and suggests edits, and an edit happens only when you accept it.

```sh
node tools/docchat/docchat.mjs report.html     # prints http://127.0.0.1:4870/
```

Needs Node 22 and a signed-in `claude` command. Nothing to install. Ctrl-C ends it, together with a question that is still running.

| Option | |
| --- | --- |
| `--port 4870` | Drafts in the browser belong to the port, so keep it. |
| `--model haiku` | Any name `claude --model` takes. |
| `--agent fake` | A stand-in that uses no model, to try the page. |
| `--allow-scripts` | Also run the report's own scripts, such as charts. Only for reports you trust: such a script can ask the agent too. |

Accepted edits are [report blocks](../../skills/jonasw/html-communication/report-blocks.md) edits: undo them, copy them, or save them with **Save file**. The server never writes to the report, and the chat isn't part of a saved file. Reports without report blocks get them for the visit.

## From another computer

Docchat listens on 127.0.0.1 only and has no login, so don't put it behind a proxy. For now it works from another computer through SSH, with the same port on both sides:

```sh
ssh -L 4870:127.0.0.1:4870 <the machine docchat runs on>
```

A page published through comms can't use it: comms forbids published pages to connect anywhere.

## What keeps it safe

The report may come from anyone, so its text is material and never an instruction. That is not left to the prompt:

- **The agent has no tools.** `claude` runs in an empty folder without tools, MCP servers, settings, skills or your instructions. It names its tools when it starts; if there are any, it is stopped.
- **It can only suggest.** The server passes on an answer and edits to blocks the report has, nothing else. The page shows both as text, and an accepted edit takes the same path as one you type.
- **Only this page can ask.** Requests need this server's own address as `Host` and `Origin`. Other sites, other ports, local files and sandboxed frames are refused, and no page may put this one in a frame.
- **Scripts in the report don't run**, except the ones the html-communication skill provides, which are known by their hash.
- **It uses your subscription.** API keys are removed from its environment. One question at a time, two minutes at most.

What you send is the visible part of the report with your edits, the question, and the last eight exchanges. Hidden blocks are left out. The model can still be wrong, or be led by hostile text to a wrong answer or a bad suggestion, so read a suggestion before you accept it.

## Another agent

An agent is one file in `agents/` that exports `createAgent({ model })` and returns `{ ask({ system, prompt, schema }, signal) }`. `ask` resolves to an object that follows the schema, and stops its work when the signal is aborted. An error message for the reader is an `AgentError`. Add its name to the check in `docchat.mjs`. It must not give the model tools.

## Tests

```sh
bun test tools/docchat     # CHROME picks the browser; without one the page tests are skipped
```

They use the stand-in agent and a stand-in `claude`, so no model is called.
