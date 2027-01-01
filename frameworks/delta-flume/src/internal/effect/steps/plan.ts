// The plan is all that the Go runner tells this program, as JSON on its input.
// It is made anew for each start, because the pass and the node's address change
// when the node restarts. So nothing of it goes into the database but its run.
import { Schema } from "effect"

const Env = Schema.Record(Schema.String, Schema.String)

/** An agent's command, without a session and a prompt. */
const Agent = Schema.Struct({ command: Schema.Array(Schema.String), env: Env })
export type Agent = typeof Agent.Type

/** A conversation with Claude Code, and where to see whether it has begun. */
const Session = Schema.Struct({ id: Schema.String, transcript: Schema.String })
export type Session = typeof Session.Type

export const Plan = Schema.Struct({
  /** Names the run. Results are saved under it. */
  run: Schema.String,
  /** Where results are saved. The agent can neither read nor write there. */
  database: Schema.String,
  /** The checkout, which is where everything runs. */
  repo: Schema.String,
  /** For an agent that starts from nothing, and for one that goes on. */
  task: Schema.String,
  update: Schema.String,
  writer: Agent,
  session: Session,
  /** Another agent, which cannot change anything. */
  reviewer: Agent,
  /** What goes in front of a command to hold it back as the agent's own are. */
  sandbox: Schema.Array(Schema.String),
  /** The environment of such a command. */
  env: Env,
  /** What only a command that speaks for the unit gets besides. */
  pass: Env,
  /** The project's own check, for a shell. */
  check: Schema.String
})
export type Plan = typeof Plan.Type
