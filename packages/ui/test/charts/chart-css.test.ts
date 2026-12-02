// @vitest-environment node
// What the charts' stylesheet must hold for layout a DOM test cannot see:
// no layout runs there, so these rules are read from the file.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const css = readFileSync(join(dirname(fileURLToPath(import.meta.url)), '../../src/styles/chart.css'), 'utf8')
const sparkline = readFileSync(join(dirname(fileURLToPath(import.meta.url)), '../../src/styles/sparkline.css'), 'utf8')

describe('chart.css', () => {
  it('lets a pointer through the line in the middle of a donut to the ring under it', () => {
    expect(css).toMatch(/\.weft-donut__total \{[^}]*pointer-events: none/)
  })

  it("gives a donut part's name the touch hit size on touch, where it is what is pressed", () => {
    // --weft-hit-min is the theme's: 24 px with a pointer, 44 px on touch.
    expect(css).toMatch(/\.weft-donut__legend li \{[^}]*min-block-size: var\(--weft-hit-min, 24px\)/)
  })

  it('keeps room for horizontal bars beside a long category name', () => {
    // The names take at most two fifths of the chart, wrap to two lines, and are cut after.
    expect(css).toMatch(/\.weft-bars \.weft-chart__body \{[^}]*grid-template-columns: fit-content\(40%\) minmax\(0, 1fr\)/)
    expect(css).toMatch(/\.weft-bars__names span \{[^}]*-webkit-line-clamp: 2/)
  })

  it('keeps a sparkline its own height in a narrow place', () => {
    // A chart's plot is 180 px tall in a narrow container, by a rule of three
    // parts (.weft-chart[data-width="narrow"] .weft-chart__plot). A sparkline
    // is 40 px whatever its width, so its rule for the plot names the narrow
    // case too, with one part more; without it the plot was 180 px in a 40 px
    // box and drew over what stood under it.
    expect(css).toMatch(/\.weft-chart\[data-width="narrow"\] \.weft-chart__plot \{ block-size: 180px; \}/)
    expect(sparkline).toMatch(/\.weft-sparkline\.weft-chart\[data-width="narrow"\] \.weft-chart__plot[^{]*\{[^}]*block-size: 100%/)
  })
})
