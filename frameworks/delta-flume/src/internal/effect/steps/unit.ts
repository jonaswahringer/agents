// The order of the steps: write, verify, review, and again until nothing is
// found. This is the part that an agent decides in the Claude runner.
import { Context, Effect, Schema } from "effect"
import { Activity, Workflow } from "effect/workflow"
import { print } from "./log.ts"

/** Why a run cannot go on, for a person. */
export class Problem extends Schema.TaggedError<Problem>()("Problem", { text: Schema.String }) {}

/** What the writer says when it has stopped. */
export const Draft = Schema.Union([
  Schema.Struct({ outcome: Schema.Literal("change"), title: Schema.String, body: Schema.String }),
  Schema.Struct({ outcome: Schema.Literal("question"), question: Schema.String }),
  Schema.Struct({ outcome: Schema.Literal("nothing") })
])
export type Draft = typeof Draft.Type
type Change = Extract<Draft, { outcome: "change" }>

/** What is wrong with a change. Nothing, when it is empty. */
export const Findings = Schema.Array(Schema.String)
export type Findings = typeof Findings.Type

/** What the steps do. Each can run again when a crash cut it off. */
export class Steps extends Context.Service<Steps, {
  /** The findings are what the round before has found. */
  readonly write: (findings: Findings) => Effect.Effect<Draft, Problem>
  readonly verify: Effect.Effect<Findings, Problem>
  readonly review: Effect.Effect<Findings, Problem>
  readonly handIn: (change: Change) => Effect.Effect<Findings, Problem>
  readonly ask: (question: string) => Effect.Effect<void, Problem>
  readonly done: Effect.Effect<void, Problem>
}>()("Steps") {}

/** How often the writer gets its change back, at most, before a human decides. */
const rounds = 3

/** One execution is one run of a unit. Its steps are saved under the run's name. */
export const Unit = Workflow.make("Unit", {
  payload: { run: Schema.String },
  error: Problem,
  idempotencyKey: ({ run }) => run
})

export const UnitLayer = Unit.toLayer(Effect.fnUntraced(function*() {
  const steps = yield* Steps
  let findings: Findings = []
  for (let round = 1; round <= rounds; round++) {
    const draft = yield* step(`write/${round}`, Draft, steps.write(findings))
    if (draft.outcome === "question") return yield* step("ask", Schema.Void, steps.ask(draft.question))
    if (draft.outcome === "nothing") return yield* step("done", Schema.Void, steps.done)
    findings = yield* step(`verify/${round}`, Findings, steps.verify)
    if (findings.length > 0) continue
    findings = yield* step(`review/${round}`, Findings, steps.review)
    if (findings.length > 0) continue
    findings = yield* step(`hand-in/${round}`, Findings, steps.handIn(draft))
    if (findings.length > 0) continue
    return yield* step("done", Schema.Void, steps.done)
  }
  yield* step("ask", Schema.Void, steps.ask(
    `The change is still not right after ${rounds} rounds. What should its agent do?\n\n${findings.join("\n\n")}`
  ))
}))

/**
 * How long a result waits before it is saved. When the node ends everything in
 * the unit's folder, what a step has started can die a moment before this
 * program. The step then looks as if it had failed, or even passed.
 */
const settle = "1 second"

/** Runs something once: after a crash, its saved result takes its place. */
const step = <A, I, R>(name: string, success: Schema.Codec<A, I>, execute: Effect.Effect<A, Problem, R>) =>
  Activity.make({
    name, success, error: Problem,
    execute: Effect.andThen(Effect.sync(() => print({ type: "step", name, state: "starts" })), execute).pipe(Effect.ensuring(Effect.sleep(settle)))
  }).pipe(Effect.tap(() => Effect.sync(() => print({ type: "step", name, state: "is saved" }))))
