import { execFile } from "node:child_process"
import { promises as fs } from "node:fs"
import path from "node:path"
import { promisify } from "node:util"
import { SessionManager } from "@earendil-works/pi-coding-agent"
import type { WorkspaceImport, WorkspaceInfo } from "../shared/ipc"

const execFileAsync = promisify(execFile)
const IGNORED_DIRECTORIES = new Set([".git", "node_modules", "dist", "out", "release", ".next", ".turbo"])

export async function workspaceInfo(directory: string): Promise<WorkspaceInfo> {
  let branch = "local"
  let branches = ["local"]
  try {
    const { stdout: current } = await execFileAsync("git", ["branch", "--show-current"], { cwd: directory })
    const { stdout: all } = await execFileAsync("git", ["branch", "--format=%(refname:short)"], { cwd: directory })
    branch = current.trim() || "HEAD"
    branches = all.split("\n").map((value) => value.trim()).filter(Boolean)
    if (!branches.includes(branch)) branches.unshift(branch)
  } catch {
    // A plain directory is a valid Pi workspace too.
  }
  return { name: path.basename(directory), path: directory, branch, branches }
}

export async function readWorkspaceImport(directory: string): Promise<WorkspaceImport> {
  const [workspace, sessions] = await Promise.all([
    workspaceInfo(directory),
    SessionManager.list(directory),
  ])
  return {
    workspace,
    sessions: sessions.slice(0, 100).map((session) => ({
      id: session.id,
      path: session.path,
      title: session.name || session.firstMessage || "Untitled session",
      modified: session.modified.getTime(),
    })),
  }
}

export async function listFiles(directory: string) {
  const files: string[] = []
  async function walk(current: string, relative = "") {
    if (files.length >= 500) return
    const entries = await fs.readdir(current, { withFileTypes: true })
    for (const entry of entries) {
      if (files.length >= 500) break
      const childRelative = path.join(relative, entry.name)
      if (entry.isDirectory()) {
        if (!IGNORED_DIRECTORIES.has(entry.name)) await walk(path.join(current, entry.name), childRelative)
      } else if (entry.isFile()) {
        files.push(childRelative.split(path.sep).join("/"))
      }
    }
  }
  await walk(directory)
  return files.sort()
}

export async function readWorkspaceFile(directory: string, filePath: string) {
  const root = path.resolve(directory)
  const target = path.resolve(root, filePath)
  if (target !== root && !target.startsWith(`${root}${path.sep}`)) throw new Error("File is outside the workspace")
  const stat = await fs.stat(target)
  if (stat.size > 2_000_000) throw new Error("File is too large to preview (2 MB limit)")
  return fs.readFile(target, "utf8")
}
