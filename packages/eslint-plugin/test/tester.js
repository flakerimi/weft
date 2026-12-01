// ESLint's RuleTester under vitest, reading .vue files with vue-eslint-parser
// and <script lang="ts"> with @typescript-eslint/parser, as the plugin's
// recommended config does.
import tsParser from '@typescript-eslint/parser'
import { RuleTester } from 'eslint'
import { afterAll, describe, it } from 'vitest'
import vueParser from 'vue-eslint-parser'

// afterAll is read by RuleTester, though its types do not list it.
/** @type {any} */ (RuleTester).afterAll = afterAll
RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

/** A tester for files named as an app names them: `file.vue` unless a case gives its own filename. */
export function tester() {
  return new RuleTester({
    languageOptions: {
      parser: vueParser,
      parserOptions: { parser: tsParser, ecmaVersion: 'latest', sourceType: 'module' },
    },
  })
}

/** A case in a page of the app, where weft/class-list looks. */
export const page = (/** @type {string} */ code) => ({ code, filename: '/app/web/pages/index.vue' })
/** A case in a .vue file that is not a page. */
export const vue = (/** @type {string} */ code) => ({ code, filename: '/app/web/components/Thing.vue' })
/** A case in a .ts file. */
export const ts = (/** @type {string} */ code) => ({ code, filename: '/app/web/answers.ts' })
