// What the rules share for a .vue file's <template>, as vue-eslint-parser
// gives it.

/**
 * The visitors of a rule: `template` for the nodes of the <template>,
 * `script` for the script's. A file the Vue parser did not parse (it has no
 * template services) gets the script's alone.
 * @param {import('eslint').Rule.RuleContext} context
 * @param {Record<string, (node: any) => void>} template
 * @param {Record<string, (node: any) => void>} [script]
 * @returns {import('eslint').Rule.RuleListener}
 */
export function visitors(context, template, script = {}) {
  const services = /** @type {any} */ (context.sourceCode.parserServices)
  return services?.defineTemplateBodyVisitor ? services.defineTemplateBodyVisitor(template, script) : script
}

/**
 * A plain attribute's value on an element (`type="text"` gives "text"),
 * `true` when the attribute is bound (`:type`, `v-bind:type`), and
 * `undefined` when the element has none of that name.
 * @param {any} element a VElement
 * @param {string} name
 * @returns {string | true | undefined}
 */
export function attribute(element, name) {
  for (const attr of element.startTag.attributes) {
    if (!attr.directive) {
      if (attr.key.name === name) return attr.value?.value ?? ''
    } else if (attr.key.name?.name === 'bind' && attr.key.argument?.name === name) {
      return true
    }
  }
  return undefined
}

/** The file's path with `/`, as the rules match it on any system. */
export const fileOf = (/** @type {import('eslint').Rule.RuleContext} */ context) => context.filename.split('\\').join('/')
