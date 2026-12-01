#!/usr/bin/env node
// weft-lint: the rules over an app's web/ folder, as JSON, for `weft check`.
// Run in the app's folder. It uses the app's eslint.config.js when there is
// one, and Weft's recommended rules when there is not, so an app needs only
// this package to be checked.
//
//   weft-lint [path...]     paths inside the app; none means web/
//
// Standard output is one JSON document, ESLint's results: an array of
// { filePath, messages: [{ ruleId, severity, message, line, column, fatal }] }.
// It exits 0 when it ran, findings or none, and 2 with one sentence on
// standard error when it could not.
import { existsSync } from 'node:fs'
import { join } from 'node:path'
import { ESLint } from 'eslint'
import plugin from '../src/index.js'

const CONFIGS = ['eslint.config.js', 'eslint.config.mjs', 'eslint.config.cjs', 'eslint.config.ts', 'eslint.config.mts', 'eslint.config.cts']

try {
  const cwd = process.cwd()
  const paths = process.argv.slice(2)
  const own = CONFIGS.some((name) => existsSync(join(cwd, name)))
  const base = { cwd, warnIgnored: false, errorOnUnmatchedPattern: false }
  const eslint = new ESLint(own ? base : { ...base, overrideConfigFile: true, overrideConfig: plugin.configs.recommended })
  const results = await eslint.lintFiles(paths.length ? paths : ['web'])
  process.stdout.write(JSON.stringify(results.map((r) => ({
    filePath: r.filePath,
    messages: r.messages.map((m) => ({ ruleId: m.ruleId, severity: m.severity, message: m.message, line: m.line ?? 0, column: m.column ?? 0, fatal: m.fatal === true })),
  }))) + '\n')
} catch (e) {
  const said = e instanceof Error ? e.message.split('\n')[0] : String(e)
  process.stderr.write(`weft-lint: the rules could not run (${said}); check eslint.config.js, or remove it to use Weft's own.\n`)
  process.exit(2)
}
