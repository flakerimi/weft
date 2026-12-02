// @weft/eslint-plugin: the rules of a Weft app that a tool can check, each
// with a message that says what to use instead. An app's eslint.config.js is
//
//   import weft from '@weft/eslint-plugin'
//   export default weft.configs.recommended
//
// and `weft check` runs it. Plain JavaScript, so ESLint loads it from an
// app's packages as it is.
import tsParser from '@typescript-eslint/parser'
import vueParser from 'vue-eslint-parser'
import classList from './rules/class-list.js'
import noApiFetch from './rules/no-api-fetch.js'
import noDeviceCheck from './rules/no-device-check.js'
import noRawControl from './rules/no-raw-control.js'
import noUiLibrary from './rules/no-ui-library.js'
import vaporOnly from './rules/vapor-only.js'

/** @type {Record<string, import('eslint').Rule.RuleModule>} */
const rules = {
  'class-list': classList,
  'no-api-fetch': noApiFetch,
  'no-device-check': noDeviceCheck,
  'no-raw-control': noRawControl,
  'no-ui-library': noUiLibrary,
  'vapor-only': vaporOnly,
}

/** @type {{ meta: { name: string }, rules: typeof rules, configs: { recommended: import('eslint').Linter.Config[] } }} */
const plugin = {
  meta: { name: '@weft/eslint-plugin' },
  rules,
  configs: { recommended: [] },
}

// Cast: ESLint's types for a parser are narrower than the parsers' own.
plugin.configs.recommended = /** @type {import('eslint').Linter.Config[]} */ (/** @type {unknown} */ ([
  // What Weft or a tool wrote is not the app's to fix.
  { ignores: ['.weft/**', '**/node_modules/**', 'web/dist/**', 'web/.weft-types/**'] },
  {
    files: ['web/**/*.vue', 'web/**/*.ts'],
    plugins: { weft: plugin },
    languageOptions: {
      // vue-eslint-parser reads a .vue file, and hands its <script>, and a
      // .ts file whole, to the TypeScript parser.
      parser: vueParser,
      parserOptions: { parser: tsParser, ecmaVersion: 'latest', sourceType: 'module' },
    },
    rules: {
      'weft/class-list': 'warn',
      'weft/no-api-fetch': 'error',
      'weft/no-device-check': 'error',
      'weft/no-raw-control': 'error',
      'weft/no-ui-library': 'error',
      'weft/vapor-only': 'error',
    },
  },
]))

export default plugin
