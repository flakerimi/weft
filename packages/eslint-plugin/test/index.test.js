// The plugin as an app uses it: `export default weft.configs.recommended` in
// eslint.config.js, linting web/ and nothing Weft or a tool wrote.
import { readFileSync } from 'node:fs'
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'
import { RAW } from '../src/components.js'
import plugin from '../src/index.js'

const app = '/app'
const eslint = new ESLint({ cwd: app, overrideConfigFile: true, overrideConfig: plugin.configs.recommended })
/** The findings for `code` as the file `path` of the app: `rule severity`, in order. */
async function lint(/** @type {string} */ path, /** @type {string} */ code) {
  const [result] = await eslint.lintText(code, { filePath: `${app}/${path}`, warnIgnored: false })
  return (result?.messages ?? []).map((m) => `${m.ruleId} ${m.severity === 2 ? 'error' : 'warning'}`)
}

describe('configs.recommended', () => {
  it('has every rule, each an error but class-list, a warning', () => {
    expect(Object.keys(plugin.rules).sort()).toEqual(['class-list', 'no-api-fetch', 'no-device-check', 'no-raw-control', 'no-ui-library', 'vapor-only'])
    const rules = Object.assign({}, ...plugin.configs.recommended.map((c) => c.rules ?? {}))
    expect(rules).toEqual({
      'weft/class-list': 'warn',
      'weft/no-api-fetch': 'error',
      'weft/no-device-check': 'error',
      'weft/no-raw-control': 'error',
      'weft/no-ui-library': 'error',
      'weft/vapor-only': 'error',
    })
  })

  it('reads the .vue and .ts files under web/, a page with TypeScript in it too', async () => {
    const page = '<script setup vapor lang="ts">\nconst n: number = 1\nconst r = fetch(\'/api/x\')\n</script>\n<template><button class="a b c d e f g h i">{{ n }}</button></template>\n'
    expect(await lint('web/pages/index.vue', page)).toEqual(['weft/no-api-fetch error', 'weft/no-raw-control error', 'weft/class-list warning'])
    expect(await lint('web/answers.ts', "import { ElButton } from 'element-plus'\nexport const isMobile: boolean = false\n")).toEqual(['weft/no-ui-library error', 'weft/no-device-check error'])
  })

  it('looks at nothing Weft or a tool wrote, nor outside web/', async () => {
    const bad = '<script setup lang="ts">const ua = navigator.userAgent</script><template><button>x</button></template>'
    for (const path of ['.weft/packages/ui/src/actions/Button.vue', 'node_modules/x/X.vue', 'web/dist/pages/index.vue', 'web/node_modules/x/X.vue']) {
      expect(await lint(path, bad), path).toEqual([])
    }
    expect(await lint('web/.weft-types/api.ts', "const r = fetch('/api/x')"), 'the generated client calls fetch itself').toEqual([])
    expect(await lint('scripts/tool.ts', 'const ua = navigator.userAgent'), 'outside web/').toEqual([])
  })

  it('says a file it cannot parse is one, where it broke, and goes on to the next', async () => {
    const [result] = await eslint.lintText('<script setup vapor lang="ts">const = 1</script><template><p /></template>', { filePath: `${app}/web/pages/broken.vue` })
    expect(result?.messages.map((m) => [m.fatal, m.line])).toEqual([[true, 1]])
    expect(await lint('web/pages/ok.vue', '<template><p>fine</p></template>')).toEqual([])
  })
})

describe('the components the messages name', () => {
  it('are all in the catalogue', () => {
    const catalog = JSON.parse(readFileSync(new URL('../../../catalog/components.json', import.meta.url), 'utf8'))
    const names = new Set((Array.isArray(catalog) ? catalog : catalog.components).map((/** @type {{ name: string }} */ c) => c.name))
    for (const name of [...Object.values(RAW.byElement), ...Object.values(RAW.byInputType), RAW.input, 'Stack', 'Grid', 'Section']) {
      expect(names.has(name), `${name} is not a component in catalog/components.json`).toBe(true)
    }
  })
})
