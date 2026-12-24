import { webkit } from '@playwright/test'
import { execFile } from 'node:child_process'
import { existsSync, readdirSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { promisify } from 'node:util'

const run = promisify(execFile)

/** Saves pictures from a video beside it, evenly spread, and returns their files. */
export async function saveFrames(video: string, count: number): Promise<string[]> {
  if (!existsSync(video)) throw new Error(`${video} does not exist.`)
  const ffmpeg = findFfmpeg()
  // Without an output it fails, after it has described the input.
  const said = await run(ffmpeg, ['-i', video]).then(
    ({ stderr }) => stderr,
    (error: { stderr?: string }) => error.stderr ?? ''
  )
  const [, hours, minutes, seconds] = /Duration: (\d+):(\d+):([\d.]+)/.exec(said) ?? []
  if (seconds === undefined) throw new Error(`${video} is not a recording that can be read.`)
  const length = Number(hours) * 3600 + Number(minutes) * 60 + Number(seconds)

  const files: string[] = []
  for (let index = 0; index < count; index++) {
    const time = ((index + 0.5) / count) * length
    const file = `${video.replace(/\.webm$/, '')}-${time.toFixed(1)}s.png`
    // Playwright's ffmpeg has no filters that take several pictures at once.
    await run(ffmpeg, [
      ...['-loglevel', 'error', '-y', '-ss', time.toFixed(3), '-i', video],
      ...['-frames:v', '1', file]
    ])
    files.push(file)
  }
  return [...new Set(files)]
}

/** The program that Playwright records with. It is beside the browsers, whose place is public. */
function findFfmpeg(): string {
  const inside = resolve(webkit.executablePath()).split('/')
  const browsers = inside
    .slice(
      0,
      inside.findLastIndex((part) => part.startsWith('webkit'))
    )
    .join('/')
  for (const folder of existsSync(browsers) ? readdirSync(browsers) : []) {
    if (!folder.startsWith('ffmpeg-')) continue
    const program = readdirSync(join(browsers, folder)).find((name) =>
      /^ffmpeg-(mac|linux)/.test(name)
    )
    if (program) return join(browsers, folder, program)
  }
  throw new Error('The ffmpeg of Playwright is missing. Run "make setup".')
}
