// A component that is not Vapor: <script setup> without `vapor`, a component
// written with `export default` (the Options API, or defineComponent), and
// an import from vue of what only the virtual DOM has.
import { fileOf, visitors } from '../template.js'

const NOT_VAPOR = new Set(['getCurrentInstance', 'h', 'defineComponent'])

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'problem',
    docs: { description: 'A component that is not written for Vapor.' },
    messages: { vapor: '{{what}} is not Vapor; write <script setup vapor lang="ts">.' },
    schema: [],
  },
  create(context) {
    const component = fileOf(context).endsWith('.vue')
    return visitors(context, {}, {
      Program() {
        if (!component) return
        const services = /** @type {any} */ (context.sourceCode.parserServices)
        const fragment = services?.getDocumentFragment?.()
        for (const el of fragment?.children ?? []) {
          if (el.type !== 'VElement' || el.name !== 'script') continue
          const has = (/** @type {string} */ name) => el.startTag.attributes.some((/** @type {any} */ a) => !a.directive && a.key.name === name)
          if (has('setup') && !has('vapor')) context.report({ loc: el.startTag.loc, messageId: 'vapor', data: { what: '<script setup> without vapor' } })
        }
      },
      ExportDefaultDeclaration(node) {
        if (component) context.report({ node, messageId: 'vapor', data: { what: 'A component written with export default' } })
      },
      ImportDeclaration(node) {
        if (node.source.value !== 'vue') return
        for (const s of node.specifiers) {
          if (s.type === 'ImportSpecifier' && NOT_VAPOR.has(s.imported.name)) context.report({ node: s, messageId: 'vapor', data: { what: s.imported.name } })
        }
      },
    })
  },
}
