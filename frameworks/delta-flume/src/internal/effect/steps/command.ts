// Runs programs and waits for them.
import { spawn } from "node:child_process"
import { Effect } from "effect"

export interface Ended {
  /** What it printed: the end of it, when it is long. */
  readonly output: string
  readonly code: number
  /** Something from outside ended it. */
  readonly killed: boolean
}

interface Options {
  readonly cwd: string
  readonly env: Readonly<Record<string, string>>
  readonly input?: string
  /** Gets every line of the output as it comes. */
  readonly onLine?: (line: string) => void
  /** After how many milliseconds it is stopped. */
  readonly limit?: number
  /** How much of the output is kept. */
  readonly keep?: number
}

export const run = ([program, ...args]: ReadonlyArray<string>, options: Options): Effect.Effect<Ended> =>
  Effect.callback<Ended>((resume) => {
    const child = spawn(program!, args, {
      cwd: options.cwd, env: options.env, stdio: ["pipe", "pipe", "pipe"],
      ...(options.limit ? { timeout: options.limit, killSignal: "SIGKILL" as const } : {})
    })
    const keep = options.keep ?? 20_000
    let output = "", rest = ""
    const take = (text: string) => { output = (output + text).slice(-keep) }
    child.stdout.setEncoding("utf8").on("data", (text: string) => {
      take(text)
      const lines = (rest + text).split("\n")
      rest = lines.pop()!
      for (const line of lines) options.onLine?.(line)
    })
    child.stderr.setEncoding("utf8").on("data", take)
    child.stdin.on("error", () => {}) // it has ended without reading
    child.stdin.end(options.input ?? "")
    child.on("error", (error) => resume(Effect.succeed({ output: String(error), code: 127, killed: false })))
    child.on("close", (code, signal) => {
      if (rest) options.onLine?.(rest)
      resume(Effect.succeed({ output, code: code ?? 1, killed: signal !== null }))
    })
  })
