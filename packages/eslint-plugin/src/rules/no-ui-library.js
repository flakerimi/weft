// An import of another UI library, or of a path under one: static, dynamic,
// or re-exported.
import { UI_LIBRARIES } from '../components.js'
import { visitors } from '../template.js'

const isLibrary = (/** @type {unknown} */ source) => typeof source === 'string' && UI_LIBRARIES.some((name) => source === name || source.startsWith(name + '/'))

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'problem',
    docs: { description: 'An import of another UI library.' },
    messages: { library: "{{source}} is another UI library; use Weft's components (weft catalog)." },
    schema: [],
  },
  create(context) {
    /** @param {any} node a node with a `source` */
    const check = (node) => {
      const source = node.source?.type === 'Literal' ? node.source.value : undefined
      if (isLibrary(source)) context.report({ node: node.source, messageId: 'library', data: { source } })
    }
    return visitors(context, {}, {
      ImportDeclaration: check,
      ImportExpression: check,
      ExportNamedDeclaration: check,
      ExportAllDeclaration: check,
    })
  },
}
