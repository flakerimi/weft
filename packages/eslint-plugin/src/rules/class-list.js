// A long list of classes written on an element of a page: a page is laid out
// with Weft's layout components, or a class of the app's own. A warning. A
// bound class (:class) is not counted, nor one outside web/pages/.
import { fileOf, visitors } from '../template.js'

/** The most classes one element of a page may have before it is said. */
const MOST = 8

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'suggestion',
    docs: { description: 'A long list of classes on an element of a page.' },
    messages: { long: "{{count}} classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own." },
    schema: [],
  },
  create(context) {
    if (!/(?:^|\/)web\/pages\//.test(fileOf(context))) return {}
    return visitors(context, {
      VAttribute(node) {
        if (node.directive || node.key.name !== 'class' || !node.value) return
        const count = String(node.value.value).split(/\s+/).filter(Boolean).length
        if (count > MOST) context.report({ loc: node.loc, messageId: 'long', data: { count: String(count) } })
      },
    })
  },
}
