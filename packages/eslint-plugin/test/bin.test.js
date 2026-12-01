// weft-lint, the command `weft check` runs: the findings of an app as JSON.
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, realpathSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterEach, describe, expect, it } from 'vitest'

const bin = fileURLToPath(new URL('../bin/weft-lint.js', import.meta.url))
/** @type {string[]} */
const made = []
afterEach(() => {
  for (const dir of made.splice(0)) rmSync(dir, { recursive: true, force: true })
})

/** An app's folder holding `files`, with this package as its @weft/eslint-plugin. */
function app(/** @type {Record<string, string>} */ files) {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), 'weft-lint-')))
  made.push(dir)
  mkdirSync(join(dir, 'node_modules/@weft'), { recursive: true })
  symlinkSync(fileURLToPath(new URL('..', import.meta.url)), join(dir, 'node_modules/@weft/eslint-plugin'), process.platform === 'win32' ? 'junction' : undefined)
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(join(dir, name, '..'), { recursive: true })
    writeFileSync(join(dir, name), text)
  }
  return dir
}
function lint(/** @type {string} */ cwd, /** @type {string[]} */ ...args) {
  const run = spawnSync(process.execPath, [bin, ...args], { cwd, encoding: 'utf8' })
  /** @type {{ filePath: string, messages: { ruleId: string | null, severity: number, message: string, line: number, column: number, fatal: boolean }[] }[]} */
  const results = run.status === 0 ? JSON.parse(run.stdout) : []
  const rel = (/** @type {string} */ p) => p.slice(cwd.length + 1).replace(/\\/g, '/')
  const findings = results.flatMap((r) => r.messages.map((m) => `${rel(r.filePath)}:${m.line}:${m.column} ${m.ruleId} ${m.severity}`))
  return { status: run.status, stderr: run.stderr, files: results.map((r) => rel(r.filePath)).sort(), findings }
}

const GOOD = '<script setup vapor lang="ts">\nconst n = 1\n</script>\n<template><p>{{ n }}</p></template>\n'
const BAD = '<template>\n  <button>Save</button>\n</template>\n'

describe('weft-lint', () => {
  it('reads web/ with Weft\'s rules when the app has no config of its own', () => {
    const dir = app({ 'web/pages/index.vue': GOOD, 'web/pages/bad.vue': BAD, 'web/answers.ts': 'export const a = 1\n', '.weft/packages/ui/src/X.vue': BAD })
    const run = lint(dir)
    expect(run.status).toBe(0)
    expect(run.files).toEqual(['web/answers.ts', 'web/pages/bad.vue', 'web/pages/index.vue'])
    expect(run.findings).toEqual(['web/pages/bad.vue:2:3 weft/no-raw-control 2'])
  })

  it('uses the app\'s eslint.config.js when it has one', () => {
    const config = "import weft from '@weft/eslint-plugin'\n\nexport default [...weft.configs.recommended, { files: ['web/**/*.vue'], rules: { 'weft/no-raw-control': 'off' } }]\n"
    const dir = app({ 'package.json': '{"type":"module"}', 'eslint.config.js': config, 'web/pages/bad.vue': BAD })
    expect(lint(dir).findings).toEqual([])
  })

  it('checks only the paths it is given, and stays silent on non-linted or ignored ones', () => {
    const dir = app({ 'web/pages/bad.vue': BAD, 'web/components/Other.vue': BAD, 'main.go': 'package main\n', 'web/dist/index.html': '<button />\n' })
    expect(lint(dir, 'web/components').findings).toEqual(['web/components/Other.vue:2:3 weft/no-raw-control 2'])
    expect(lint(dir, 'main.go')).toMatchObject({ status: 0, findings: [] })
    expect(lint(dir, 'web/dist')).toMatchObject({ status: 0, findings: [] })
  })

  it('reports a file it cannot parse as a finding, and exits 0', () => {
    const dir = app({ 'web/pages/broken.vue': '<script setup vapor lang="ts">\nconst = 1\n</script>\n<template><p /></template>\n' })
    const run = lint(dir)
    expect(run.status).toBe(0)
    expect(run.findings).toEqual(['web/pages/broken.vue:2:6 null 2'])
  })

  it('says in one sentence when the app\'s config cannot be read, and exits 2', () => {
    const dir = app({ 'package.json': '{"type":"module"}', 'eslint.config.js': 'export default nothing\n', 'web/pages/index.vue': GOOD })
    const run = lint(dir)
    expect(run.status).toBe(2)
    expect(run.stderr).toMatch(/^weft-lint: the rules could not run \(.+\); check eslint\.config\.js, or remove it to use Weft's own\.\n$/)
  })
})
