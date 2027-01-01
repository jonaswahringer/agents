// Gives Claude Code one task and gets an answer of a fixed shape.
import { globSync } from "node:fs"
import { Effect, Schema } from "effect"
import { run } from "./command.ts"
import type { Agent, Session } from "./plan.ts"
import { Problem } from "./unit.ts"

interface Question<A> {
  readonly agent: Agent
  readonly repo: string
  readonly answer: Schema.Codec<A, unknown>
  /** For an agent that starts from nothing. */
  readonly prompt: string
  /** The session it goes on in, and what it is told then. Without one, it always starts from nothing. */
  readonly goOn?: { readonly session: Session; readonly prompt: string }
}

/** How often an agent that something has killed is started again. */
const again = 2

export const ask = <A>(q: Question<A>): Effect.Effect<A, Problem> =>
  Effect.gen(function*() {
    // Claude takes only an object, and an answer can be a union or a list.
    const Answer = Schema.Struct({ answer: q.answer })
    const schema = JSON.stringify(Schema.toJsonSchemaDocument(Answer).schema)
    for (let killed = 0;; killed++) {
      // A session that has begun goes on, also after a crash in the middle of it.
      const known = q.goOn !== undefined && globSync(q.goOn.session.transcript).length > 0
      const session = q.goOn === undefined ? ["--no-session-persistence"] : [known ? "--resume" : "--session-id", q.goOn.session.id]
      let result: { is_error?: boolean; result?: string; subtype?: string; structured_output?: unknown } | undefined
      const ended = yield* run([...q.agent.command, ...session, "--json-schema", schema], {
        cwd: q.repo, env: q.agent.env, input: known ? q.goOn!.prompt : q.prompt,
        onLine: (line) => {
          process.stdout.write(line + "\n") // it prints one for each of its steps
          if (line.startsWith("{\"")) {
            const said = parse(line)
            if (said?.type === "result") result = said
          }
        }
      })
      if (ended.killed && killed < again) continue
      if (result === undefined) return yield* new Problem({ text: lastLine(ended.output) || `Claude Code ended with ${ended.code}` })
      if (result.is_error) return yield* new Problem({ text: result.result || result.subtype || "Claude Code failed" })
      return yield* Schema.decodeUnknownEffect(Answer)(result.structured_output).pipe(
        Effect.map(({ answer }) => answer),
        Effect.mapError(() => new Problem({ text: "the agent's answer does not have the shape it was asked for" }))
      )
    }
  })

const parse = (line: string) => {
  try {
    return JSON.parse(line)
  } catch {
    return undefined
  }
}

const lastLine = (output: string) => output.trim().split("\n").filter((line) => !line.startsWith("{")).at(-1) ?? ""
