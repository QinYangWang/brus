import path from "node:path"
import { app } from "electron"
import { cp, mkdir, readFile, readdir, stat, writeFile } from "node:fs/promises"
import type { MigrationCategoryInfo, MigrationResolution, MigrationState } from "../shared/ipc"

export type MigrationChoice = "migrated" | "fresh" | "none"

const CATEGORY_PATHS: Record<string, string[]> = {
  settings: ["settings.json", "keybindings.json"],
  credentials: ["auth.json"],
  models: ["models.json", "models-store.json"],
  sessions: ["sessions"],
  extensions: ["extensions", "git"],
  skills: ["skills"],
  prompts: ["prompts"],
  themes: ["themes"],
  instructions: [
    "AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "SYSTEM.md", "APPEND_SYSTEM.md",
  ],
}

function brusAgentDirectory() {
  return process.env.BRUS_AGENT_DIR ?? path.join(app.getPath("home"), ".brus", "agent")
}

function legacyAgentDirectory() {
  return process.env.BRUS_LEGACY_AGENT_DIR ?? path.join(app.getPath("home"), ".pi", "agent")
}

export function configureBrusAgentDirectory() {
  const directory = brusAgentDirectory()
  // Pi intentionally reads this variable at call time, including SessionManager paths.
  process.env.PI_CODING_AGENT_DIR = directory
  return directory
}

async function isDirectory(directory: string) {
  try {
    return (await stat(directory)).isDirectory()
  } catch {
    return false
  }
}

async function countEntries(source: string, relativePath: string): Promise<number> {
  const target = path.join(source, relativePath)
  try {
    const info = await stat(target)
    if (info.isFile()) return 1
    if (!info.isDirectory()) return 0
    let count = 0
    async function walk(directory: string) {
      for (const entry of await readdir(directory, { withFileTypes: true })) {
        count++
        if (entry.isDirectory()) await walk(path.join(directory, entry.name))
      }
    }
    await walk(target)
    return count
  } catch {
    return 0
  }
}

async function readChoice(marker: string): Promise<MigrationChoice | null> {
  try {
    const value = JSON.parse(await readFile(marker, "utf8")) as { choice?: MigrationChoice }
    return value.choice ?? null
  } catch {
    return null
  }
}

async function readMigratedCategories(marker: string): Promise<string[]> {
  try {
    const value = JSON.parse(await readFile(marker, "utf8")) as { categories?: string[] }
    return value.categories ?? []
  } catch {
    return []
  }
}

async function writeChoice(directory: string, choice: MigrationChoice, categories: string[] = []) {
  await mkdir(directory, { recursive: true })
  await writeFile(path.join(directory, "migration.json"), `${JSON.stringify({
    version: 1,
    choice,
    categories,
    at: new Date().toISOString(),
  }, null, 2)}\n`, "utf8")
}

export async function prepareBrusAgentDirectory(): Promise<MigrationState> {
  const destination = brusAgentDirectory()
  const source = legacyAgentDirectory()
  await mkdir(destination, { recursive: true })

  if (await readChoice(path.join(destination, "migration.json"))) return { required: false, categories: [] }
  if (!(await isDirectory(source)) || path.resolve(source) === path.resolve(destination)) {
    await writeChoice(destination, "none")
    return { required: false, categories: [] }
  }

  return scanMigrationOptions(source, [])
}

async function scanMigrationOptions(source: string, migratedCategories: string[]): Promise<MigrationState> {
  const categories: MigrationCategoryInfo[] = []
  for (const [id, paths] of Object.entries(CATEGORY_PATHS)) {
    let count = 0
    for (const relativePath of paths) count += await countEntries(source, relativePath)
    if (count > 0) categories.push({ id, count, migrated: migratedCategories.includes(id) })
  }
  return { required: categories.length > 0, categories }
}

export async function getBrusMigrationOptions() {
  const source = legacyAgentDirectory()
  const destination = brusAgentDirectory()
  if (!(await isDirectory(source)) || path.resolve(source) === path.resolve(destination)) {
    return { required: false, categories: [] }
  }
  const migrated = await readMigratedCategories(path.join(destination, "migration.json"))
  return scanMigrationOptions(source, migrated)
}

export async function resolveBrusMigration(resolution: MigrationResolution) {
  const destination = brusAgentDirectory()
  const source = legacyAgentDirectory()
  if (resolution.action === "fresh") {
    await writeChoice(destination, "fresh")
    return
  }

  const selected = new Set(resolution.categories.filter((id) => id in CATEGORY_PATHS))
  for (const id of selected) {
    for (const relativePath of CATEGORY_PATHS[id]) {
      const sourcePath = path.join(source, relativePath)
      const destinationPath = path.join(destination, relativePath)
      try {
        await stat(sourcePath)
        await mkdir(path.dirname(destinationPath), { recursive: true })
        // Copy only. The existing Pi profile is never moved, overwritten or deleted.
        await cp(sourcePath, destinationPath, { recursive: true, force: true, errorOnExist: false })
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error
      }
    }
  }
  const previous = await readMigratedCategories(path.join(destination, "migration.json"))
  await writeChoice(destination, "migrated", [...new Set([...previous, ...selected])])
}
