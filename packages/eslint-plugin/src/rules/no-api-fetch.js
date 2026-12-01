// fetch() of a path under /api, written out: the app calls its server through
// the typed client weft gen writes, which knows each route's types and sends
// the token a write needs.
import { visitors } from '../template.js'

const API = /^\/api(?:[/?#]|$)/

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'problem',
    docs: { description: 'A fetch of the app\'s own API by its path.' },
    messages: { fetch: "Call the server through api from web/.weft-types/api.ts, not fetch('{{path}}')." },
    schema: [],
  },
  create(context) {
    return visitors(context, {}, {
      CallExpression(node) {
        const callee = node.callee
        const isFetch =
          (callee.type === 'Identifier' && callee.name === 'fetch') ||
          (callee.type === 'MemberExpression' &&
            !callee.computed &&
            callee.property.name === 'fetch' &&
            callee.object.type === 'Identifier' &&
            ['window', 'globalThis', 'self'].includes(callee.object.name))
        const arg = node.arguments[0]
        if (!isFetch || !arg) return
        /** @type {string | undefined} */
        let path
        if (arg.type === 'Literal' && typeof arg.value === 'string') path = arg.value
        // A template's text up to its first ${}, then … for the rest.
        else if (arg.type === 'TemplateLiteral') path = (arg.quasis[0]?.value.cooked ?? '') + (arg.expressions.length ? '…' : '')
        if (path !== undefined && API.test(path)) context.report({ node, messageId: 'fetch', data: { path } })
      },
    })
  },
}
