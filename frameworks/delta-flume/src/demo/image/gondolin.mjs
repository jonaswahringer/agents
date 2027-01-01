// Writes the manifest of a Gondolin image whose disk was changed: the disk's
// checksum and the id that follows from it.
// usage: GONDOLIN_SDK=<where it is installed> node gondolin.mjs <folder of the image>
import { createReadStream, readFileSync, writeFileSync } from "node:fs"
import { createHash } from "node:crypto"
import { createRequire } from "node:module"
import { dirname, join } from "node:path"
import { pathToFileURL } from "node:url"

const sdk = createRequire(process.env.GONDOLIN_SDK + "/").resolve("@earendil-works/gondolin")
const { computeAssetBuildId } = await import(pathToFileURL(join(dirname(sdk), "assets.js")).href)
const file = join(process.argv[2], "manifest.json")
const manifest = JSON.parse(readFileSync(file))
const hash = createHash("sha256")
for await (const chunk of createReadStream(join(process.argv[2], manifest.assets.rootfs))) hash.update(chunk)
manifest.checksums.rootfs = hash.digest("hex")
manifest.buildId = computeAssetBuildId({ arch: manifest.config.arch, checksums: manifest.checksums })
writeFileSync(file, JSON.stringify(manifest, null, 2) + "\n")
console.log(manifest.buildId)
