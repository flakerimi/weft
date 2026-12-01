// A check of the device: what the browser says it is (navigator.userAgent,
// .platform, .maxTouchPoints), or a name such as isMobile being declared.
// Weft's components adapt from inside, by input, surface and width.
import { visitors } from '../template.js'

const NAVIGATOR = new Set(['userAgent', 'platform', 'maxTouchPoints'])
const DEVICE_NAME = /^is(Mobile|Tablet|Desktop|Phone|IOS|Android)$/

/** Is `node` the browser's navigator: `navigator`, or `window.navigator` and the like? */
const isNavigator = (/** @type {any} */ node) =>
  (node.type === 'Identifier' && node.name === 'navigator') ||
  (node.type === 'MemberExpression' && !node.computed && node.property.name === 'navigator' && node.object.type === 'Identifier' && ['window', 'globalThis', 'self'].includes(node.object.name))

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'problem',
    docs: { description: 'A check of the device, by its name or its user agent.' },
    messages: { device: 'Do not check the device; use useWeft() for input and surface, and useWidth() for width.' },
    schema: [],
  },
  create(context) {
    /** Reports each name a declaration binds that is a device's. @param {any} id */
    const declared = (id) => {
      if (!id) return
      if (id.type === 'Identifier') {
        if (DEVICE_NAME.test(id.name)) context.report({ node: id, messageId: 'device' })
      } else if (id.type === 'ObjectPattern') {
        for (const p of id.properties) declared(p.type === 'RestElement' ? p.argument : p.value)
      } else if (id.type === 'ArrayPattern') {
        for (const e of id.elements) declared(e)
      } else if (id.type === 'AssignmentPattern') {
        declared(id.left)
      }
    }
    return visitors(context, {}, {
      MemberExpression(node) {
        if (!node.computed && NAVIGATOR.has(node.property.name) && isNavigator(node.object)) context.report({ node, messageId: 'device' })
      },
      VariableDeclarator: (node) => declared(node.id),
      FunctionDeclaration: (node) => declared(node.id),
    })
  },
}
