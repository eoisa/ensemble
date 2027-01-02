import { randomUUID } from 'node:crypto'
import { constants } from 'node:fs'
import { link, lstat, open, rm, writeFile } from 'node:fs/promises'
import { basename, dirname, extname, isAbsolute, join } from 'node:path'
import { TaskError, line, validTaskPath, type TaskEvidence } from './task-format.js'
import { shareableTaskText } from './task-repository.js'

export const taskFileTypes = Object.freeze([
  'txt',
  'md',
  'markdown',
  'csv',
  'tsv',
  'json',
  'log',
  'rst',
  'yaml',
  'yml',
])

/** A private selection made through the host's file chooser. Retain locally. */
export interface TaskFile {
  path: string
  name: string
  device: number
  inode: number
  size: number
  modified: number
  changed: number
}
const unavailable = () =>
  new TaskError(
    'source',
    'Check the selected files. Use up to four regular UTF-8 text files, at most 32 KB in total, without credentials.',
  )
const changed = () =>
  new TaskError('expired', 'A selected file changed. Attach it again in a new plan.')
function validLocation(path: string) {
  return (
    typeof path === 'string' &&
    isAbsolute(path) &&
    !/[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(path)
  )
}
function attachment(path: string) {
  return (
    validLocation(path) &&
    validTaskPath(basename(path)) &&
    taskFileTypes.includes(extname(path).slice(1).toLowerCase())
  )
}
const maxSize = 32768
/** Check only metadata before the read is approved. Never expand a directory. */
export async function inspectTaskFiles(
  paths: readonly string[],
  signal?: AbortSignal,
): Promise<TaskFile[]> {
  if (
    !Array.isArray(paths) ||
    paths.length > 4 ||
    paths.length === 0 ||
    new Set(paths).size !== paths.length
  )
    throw unavailable()
  let total = 0
  return Promise.all(
    paths.map(async (path) => {
      signal?.throwIfAborted()
      if (!attachment(path)) throw unavailable()
      const meta = await lstat(path).catch(() => {
        throw unavailable()
      })
      if (!meta.isFile() || !meta.size || (total += meta.size) > maxSize) throw unavailable()
      return {
        path,
        name: basename(path),
        device: meta.dev,
        inode: meta.ino,
        size: meta.size,
        modified: meta.mtimeMs,
        changed: meta.ctimeMs,
      }
    }),
  )
}

/** Read the exact approved files once. Never expose an absolute path in evidence. */
export async function readTaskFiles(
  selection: readonly TaskFile[],
  signal?: AbortSignal,
): Promise<TaskEvidence[]> {
  const files = structuredClone(selection)
  if (!Array.isArray(files) || !files.length || files.length > 4) throw unavailable()
  const items: TaskEvidence[] = []
  let total = 0
  for (const file of files) {
    signal?.throwIfAborted()
    if (
      !file ||
      !attachment(file.path) ||
      basename(file.path) !== file.name ||
      !Number.isSafeInteger(file.size) ||
      file.size <= 0 ||
      (total += file.size) > maxSize
    )
      throw unavailable()
    const handle = await open(
      file.path,
      constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK,
    ).catch(() => {
      throw changed()
    })
    try {
      const verify = async () => {
        const s = await handle.stat()
        if (
          !s.isFile() ||
          s.dev !== file.device ||
          s.ino !== file.inode ||
          s.size !== file.size ||
          s.mtimeMs !== file.modified ||
          s.ctimeMs !== file.changed
        )
          throw changed()
      }
      await verify()
      const bytes = Buffer.alloc(file.size)
      if ((await handle.read(bytes, 0, file.size, 0)).bytesRead !== file.size) throw changed()
      await verify()
      signal?.throwIfAborted()
      let text: string
      try {
        text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
      } catch {
        throw unavailable()
      }
      if (!line(text, maxSize) || !shareableTaskText(text)) throw unavailable()
      items.push({ title: file.name, text })
    } finally {
      await handle.close()
    }
  }
  return items
}

/** Use only inside an approved file.export action. Must be a new host-selected
 * path. Publish complete bytes atomically without replacing an existing entry. */
export async function exportTaskFile(path: string, contents: string, signal?: AbortSignal) {
  if (
    !validLocation(path) ||
    !validTaskPath(basename(path)) ||
    !line(contents, 512 * 1024) ||
    Buffer.from(contents).toString() !== contents
  )
    throw new TaskError('input', 'Choose a new file name for the export.')
  signal?.throwIfAborted()
  const temp = join(dirname(path), '.ensemble-export-' + randomUUID())
  try {
    await writeFile(temp, contents, { mode: 0o600, flag: 'wx', signal, flush: true })
    signal?.throwIfAborted()
    await link(temp, path)
  } catch (e) {
    signal?.throwIfAborted()
    if ((e as NodeJS.ErrnoException).code === 'EEXIST')
      throw new TaskError('action', 'Choose a new file name. The existing file was left unchanged.')
    throw new TaskError(
      'action',
      'Could not save this file. Check the destination and available space.',
    )
  } finally {
    await rm(temp, { force: true })
  }
  return 'Saved ' + basename(path)
}
