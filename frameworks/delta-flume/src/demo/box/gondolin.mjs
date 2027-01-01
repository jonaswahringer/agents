// Holds one Gondolin machine open and runs programs in it for whoever connects
// to its socket. A machine lives as long as this program.
// usage: node gondolin.mjs <label> <image> <cpus> <memoryMB> <socket> [checkpoint]
//
// A caller sends one line of JSON, {args, env}, and then the program's input.
// {sleep: <file>} ends the machine and keeps its disk, {close: true} only ends it.
// It gets packets back: one byte for the kind (1 output, 2 errors, 3 exit
// code), four for the length, and the content.
import { createServer } from "node:net"
import { rmSync, renameSync } from "node:fs"
import { createRequire } from "node:module"
import { PassThrough } from "node:stream"
import { pathToFileURL } from "node:url"

const sdk = await import(pathToFileURL(createRequire(process.env.GONDOLIN_SDK + "/").resolve("@earendil-works/gondolin")).href)
const [label, image, cpus, memory, socket, checkpoint] = process.argv.slice(2)
// Not netEnabled: false. In Gondolin 0.15 that opens a hidden way: the machine
// then uses this computer's network directly, its local services included. A
// network whose every request is refused is really closed.
const closed = { httpHooks: { isRequestAllowed: () => false, isIpAllowed: () => false }, allowWebSockets: false, dns: { mode: "synthetic" } }
const options = { sessionLabel: label, cpus: Number(cpus), memory: memory + "M", ...closed }
const vm = checkpoint
  ? await (await sdk.VmCheckpoint.load(checkpoint)).resume({ ...options, sandbox: { imagePath: image } })
  : await sdk.VM.create({ ...options, sandbox: { imagePath: image }, rootfs: { mode: "cow", size: "8G" } })
await vm.start()

const packet = (kind, content) => {
  const head = Buffer.alloc(5)
  head[0] = kind
  head.writeUInt32BE(content.length, 1)
  return Buffer.concat([head, content])
}

// end closes the machine, and first saves its disk if there is a file for it.
// Whoever asks while it saves waits for the same. The file is new or the old
// one, and never half of one.
let ending
const end = (disk) => (ending ??= (async () => {
  if (disk) {
    const half = disk.replace(/qcow2$/, "half.qcow2")
    rmSync(half, { force: true })
    await vm.checkpoint(half)
    renameSync(half, disk)
  } else await Promise.race([vm.close(), new Promise((go) => setTimeout(go, 5000))])
  rmSync(socket, { force: true }) // nobody finds this one any more
})().catch((error) => {
  ending = undefined // it is still there, and can be asked again
  throw error
}))

// close does not wait for a save: nobody needs the work any more.
let closing
const close = () => (closing ??= Promise.race([vm.close(), new Promise((go) => setTimeout(go, 5000))]).finally(() => rmSync(socket, { force: true })))

const run = async (caller, request) => {
  const gone = new AbortController()
  caller.on("close", () => gone.abort())
  caller.on("error", () => gone.abort())
  if (request.sleep || request.close) {
    await (request.close ? close() : end(request.sleep))
    caller.end(packet(3, Buffer.from("0")), () => process.exit(0))
    return setTimeout(() => process.exit(0), 500) // the caller may be gone
  }
  // The machine reads a copy, because it closes what it reads at the end, and
  // the answer still has to go back to the caller.
  const program = vm.exec(request.args, {
    env: request.env, cwd: request.cwd, stdin: caller.pipe(new PassThrough()), stdout: "pipe", stderr: "pipe", signal: gone.signal,
  })
  const pass = async (from, kind) => {
    for await (const chunk of from) if (!caller.write(packet(kind, chunk))) await new Promise((go) => { caller.once("drain", go); caller.once("close", go) })
  }
  const [result] = await Promise.all([program.result, pass(program.stdout, 1), pass(program.stderr, 2)])
  caller.end(packet(3, Buffer.from(String(result.signal ? 128 + result.signal : result.exitCode))))
}

const server = createServer({ allowHalfOpen: true }, (caller) => {
  let head = Buffer.alloc(0)
  const read = () => {
    for (let chunk; (chunk = caller.read()) !== null;) {
      head = Buffer.concat([head, chunk])
      const end = head.indexOf(10)
      if (end < 0) continue
      caller.removeListener("readable", read)
      if (end + 1 < head.length) caller.unshift(head.subarray(end + 1))
      run(caller, JSON.parse(head.subarray(0, end))).catch((error) => {
        caller.end(Buffer.concat([packet(2, Buffer.from(String(error.message ?? error) + "\n")), packet(3, Buffer.from("125"))]))
      })
      return
    }
  }
  caller.on("readable", read)
  caller.on("error", () => {})
})
rmSync(socket, { force: true })
process.umask(0o077)
server.listen(socket + ".new", () => renameSync(socket + ".new", socket))
for (const signal of ["SIGTERM", "SIGINT"]) process.on(signal, () => end(socket.replace(/sock$/, "qcow2")).finally(() => process.exit(0)))
