// What is printed goes into the unit's log. The node's watcher takes a log that
// does not grow for an agent that hangs, and the Go runner reads the problem.

type Line =
  | { readonly type: "step"; readonly name: string; readonly state: "starts" | "is saved" }
  | { readonly type: "ran"; readonly command: string; readonly code: number; readonly output: string }
  | { readonly type: "problem"; readonly problem: string }

/** Every line is JSON, so nothing that a command prints can pass for one. */
export const print = (line: Line): void => {
  process.stdout.write(JSON.stringify(line) + "\n")
}
