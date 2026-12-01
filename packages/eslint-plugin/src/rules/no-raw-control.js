// A raw <button>, <select>, <textarea>, <dialog> or <input> in a template,
// where Weft has a component: the message names it. <input type="hidden"> is
// let through, since nothing of Weft's takes its place.
import { RAW } from '../components.js'
import { attribute, visitors } from '../template.js'

/** @type {import('eslint').Rule.RuleModule} */
export default {
  meta: {
    type: 'problem',
    docs: { description: "A raw control where Weft has a component for it." },
    messages: { raw: "<{{el}}> is a raw control; use Weft's {{component}} (weft catalog {{component}})." },
    schema: [],
  },
  create(context) {
    return visitors(context, {
      VElement(node) {
        // As written: <Button> is a component, <button> the element.
        const el = node.rawName
        let component = RAW.byElement[el]
        if (el === 'input') {
          const type = attribute(node, 'type')
          if (type === 'hidden') return
          component = (typeof type === 'string' && RAW.byInputType[type]) || RAW.input
        }
        if (component) context.report({ loc: node.startTag.loc, messageId: 'raw', data: { el, component } })
      },
    })
  },
}
