// Shared by the chart tests: the plot's box, and a pointer over it.
import { $ } from '../overlays/helpers.ts'

/** Give the plot a box `width` px wide at the left of the page, as layout would. */
export function boxPlot(width = 400, root: ParentNode = document) {
  const plot = $('.weft-chart__plot', root)
  plot.getBoundingClientRect = () => ({ left: 0, top: 0, width, height: 200, right: width, bottom: 200, x: 0, y: 0, toJSON() {} }) as DOMRect
  return plot
}

/** A pointer event of `type` at `x` px from the plot's left. */
export function pointer(target: Element, type: string, x: number, pointerType = 'mouse') {
  target.dispatchEvent(new PointerEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: 50, pointerType }))
}
