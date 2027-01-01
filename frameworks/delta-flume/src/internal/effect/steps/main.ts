// Leads one run of a unit through its steps, and goes on where it was after a crash.
import { text } from "node:stream/consumers"
import { NodeCrypto, NodeServices } from "@effect/platform-node"
import { SqliteClient } from "@effect/sql-sqlite-node"
import { Cause, Effect, Exit, Layer, Option, Schema } from "effect"
import { ClusterWorkflowEngine, SingleRunner } from "effect/cluster"
import { print } from "./log.ts"
import { Plan } from "./plan.ts"
import { stepsFor } from "./steps.ts"
import { Unit, UnitLayer } from "./unit.ts"

const plan = Schema.decodeUnknownSync(Plan)(JSON.parse(await text(process.stdin)))

const Engine = ClusterWorkflowEngine.layer.pipe(
  // The node has locked the unit's folder, so no other process can use this
  // database. A lock that a crash has left is only in the way.
  Layer.provideMerge(SingleRunner.layer({ runnerStorage: "memory", shardingConfig: { entityMessagePollInterval: 200 } })),
  Layer.provide(SqliteClient.layer({ filename: plan.database })),
  Layer.provide([NodeCrypto.layer, NodeServices.layer])
)

const exit = await Effect.runPromiseExit(
  Unit.execute({ run: plan.run }).pipe(
    Effect.provide(UnitLayer.pipe(Layer.provide(stepsFor(plan)), Layer.provideMerge(Engine)))
  )
)
if (Exit.isFailure(exit)) {
  const problem = Option.getOrUndefined(Cause.findErrorOption(exit.cause))
  print({ type: "problem", problem: problem?._tag === "Problem" ? problem.text : Cause.pretty(exit.cause) })
}
process.exit(Exit.isSuccess(exit) ? 0 : 1)
