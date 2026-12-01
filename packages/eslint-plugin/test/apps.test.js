// The rules over the apps this repository holds: the template `weft create`
// writes and the example shop. Neither has a finding, so a new app starts
// clean, and a rule that cries wolf at Weft's own apps is seen here.
import { fileURLToPath } from 'node:url'
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'
import plugin from '../src/index.js'

describe('the rules over the repository\'s apps', () => {
  for (const app of ['templates/app', 'examples/shop']) {
    it(`finds nothing in ${app}`, async () => {
      const cwd = fileURLToPath(new URL(`../../../${app}`, import.meta.url))
      const eslint = new ESLint({ cwd, overrideConfigFile: true, overrideConfig: plugin.configs.recommended })
      const results = await eslint.lintFiles(['web'])
      const slash = (/** @type {string} */ p) => p.replace(/\\/g, '/')
      // It read the app's files: more than a handful, pages among them.
      expect(results.length).toBeGreaterThan(5)
      expect(results.some((r) => slash(r.filePath).includes('/web/pages/'))).toBe(true)
      const findings = results.flatMap((r) => r.messages.map((m) => `${slash(r.filePath).slice(cwd.length + 1)}:${m.line}:${m.column}: ${m.message} (${m.ruleId})`))
      expect(findings).toEqual([])
    })
  }
})
