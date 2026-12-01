import { afterEach, describe, expect, it } from 'vitest'
import SparkCases from '../fixtures/charts/SparkCases.vue'
import { mount } from '../mount.ts'
import { $, $$, key, reset, settle } from '../overlays/helpers.ts'
import { boxPlot, pointer } from './helpers.ts'

let unmount: (() => void) | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  reset()
})
async function spark(props: Record<string, unknown> = {}) {
  const m = mount(SparkCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const svg = () => $<SVGSVGElement>('.weft-sparkline svg')
const said = () => $('.weft-chart__said').textContent

describe('Sparkline', () => {
  it('is an image named by its label, which takes focus, with no axes or legend', async () => {
    await spark()
    expect(svg().getAttribute('role')).toBe('img')
    expect(svg().getAttribute('aria-label')).toBe('Sign-ups this week')
    expect(svg().getAttribute('tabindex')).toBe('0')
    expect($('.weft-chart__y')).toBeNull()
    expect($('.weft-chart__x')).toBeNull()
    expect($('.weft-chart__legend')).toBeNull()
  })

  it('draws its values from the lowest at the bottom to the highest at the top, in the first chart colour', async () => {
    await spark()
    const line = $('path.weft-chart__line')
    expect(line.getAttribute('d')).toBe('M0 100L33.33 33.33L66.67 66.67L100 0')
    expect(line.dataset.series).toBe('1')
    expect($('path.weft-chart__area')).toBeNull()
  })

  it('fills under its line with area', async () => {
    await spark({ area: true })
    expect($('path.weft-chart__area').getAttribute('d')).toBe('M0 100L33.33 33.33L66.67 66.67L100 0L100 100L66.67 100L33.33 100L0 100Z')
  })

  it('draws equal values level, across the middle', async () => {
    await spark({ values: [4, 4, 4] })
    expect($('path.weft-chart__line').getAttribute('d')).toBe('M0 50L50 50L100 50')
  })

  it('carries a hidden table of its values, in order', async () => {
    await spark({ values: [1200, 1450] })
    const table = $('.weft-chart__data.weft-visually-hidden > table')
    expect($('caption', table).textContent).toBe('Sign-ups this week')
    expect($$('tbody tr', table).map((tr) => [...tr.children].map((c) => `${c.tagName}:${c.textContent}`))).toEqual([
      ['TH:1', 'TD:1,200'],
      ['TH:2', 'TD:1,450'],
    ])
  })

  it('draws its "No data" state with no values', async () => {
    await spark({ values: [] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
    expect($('path.weft-chart__line')).toBeNull()
    expect($('table')).toBeNull()
  })

  it('moves its tooltip with the arrow keys, and says which value it is', async () => {
    await spark()
    svg().focus()
    key('ArrowRight')
    await settle()
    expect($('.weft-chart__tip').textContent).toBe('3')
    expect(said()).toBe('1 of 4: 3')
    key('End')
    await settle()
    expect(said()).toBe('4 of 4: 9')
    expect($('.weft-chart__dot').style.left).toBe('100%')
    expect($('.weft-chart__dot').style.top).toBe('0%')
    key('Escape')
    await settle()
    expect($('.weft-chart__tip')).toBeNull()
  })

  it('shows the nearest value under a pointer, and on a press on touch', async () => {
    await spark()
    const plot = boxPlot(300)
    pointer(plot, 'pointermove', 110)
    await settle()
    // The tooltip shows it; a mouse crossing the plot is not said, a press is.
    expect($('.weft-chart__tip').textContent).toContain('7')
    expect(said()).toBe('')
    pointer(plot, 'pointerleave', 110)
    await settle()
    expect($('.weft-chart__tip')).toBeNull()
    pointer(plot, 'pointerdown', 290, 'touch')
    await settle()
    expect(said()).toBe('4 of 4: 9')
  })

  it('draws NaN and Infinity as gaps, and nothing else as "No data"', async () => {
    await spark({ values: [3, NaN, 5, Infinity, 9] })
    const d = $('path.weft-chart__line').getAttribute('d')!
    expect(d).not.toMatch(/NaN|Infinity/)
    expect(d).toBe('M0 100M50 66.67M100 0')
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['13', '2', '35', '4', '59'])
    unmount!()
    await spark({ values: [NaN, -Infinity] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
    expect($('table')).toBeNull()
  })

  it('marks a single value, and a value alone between gaps', async () => {
    await spark({ values: [7] })
    expect($('path.weft-chart__point').getAttribute('d')).toBe('M50 50L50 50')
    unmount!()
    await spark({ values: [3, NaN, 5, 9] })
    expect($('path.weft-chart__point').getAttribute('d')).toBe('M0 100L0 100')
  })

  it('redraws in place as values are added', async () => {
    const m = await spark()
    const line = $('path.weft-chart__line')
    ;(m.exposed.add as (v: number) => void)(1)
    await settle()
    expect($('path.weft-chart__line')).toBe(line)
    expect(line.getAttribute('d')).toBe('M0 75L25 25L50 50L75 0L100 100')
    expect($$('tbody tr').length).toBe(5)
  })
})
