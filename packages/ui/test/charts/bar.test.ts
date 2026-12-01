import { afterEach, describe, expect, it } from 'vitest'
import BarCases from '../fixtures/charts/BarCases.vue'
import { mount } from '../mount.ts'
import { $, $$, key, reset, settle } from '../overlays/helpers.ts'
import { boxPlot, pointer } from './helpers.ts'

let unmount: (() => void) | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  reset()
})
async function chart(props: Record<string, unknown> = {}) {
  const m = mount(BarCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const svg = () => $<SVGSVGElement>('svg.weft-chart__svg')
const bars = () => $$('path.weft-chart__bar').map((p) => p.getAttribute('d'))
const said = () => $('.weft-chart__said').textContent

describe('BarChart', () => {
  it('is an image named by its label, with a hidden table of its data and the key hint', async () => {
    await chart()
    expect(svg().getAttribute('role')).toBe('img')
    expect(svg().getAttribute('aria-label')).toBe('Orders by month')
    expect(svg().getAttribute('tabindex')).toBe('0')
    expect($('caption').textContent).toBe('Orders by month')
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Jan10', 'Feb20'])
    expect(document.getElementById(svg().getAttribute('aria-describedby')!)!.textContent).toBe('Use the arrow keys to move between points.')
  })

  it('draws a bar per value from zero, each category in a band of its own', async () => {
    await chart()
    // 0 to 20 in fives. Two bands of 50: a bar 70% of its band, at its middle.
    expect($$('.weft-chart__y span').map((s) => s.textContent)).toEqual(['20', '15', '10', '5', '0'])
    expect(bars()).toEqual(['M7.5 50H42.5V100H7.5ZM57.5 0H92.5V100H57.5Z'])
    expect($('path.weft-chart__bar').dataset.series).toBe('1')
    // The labels sit under their bands, none pinned to an edge.
    expect($$('.weft-chart__x span').map((s) => [s.textContent, s.style.left])).toEqual([['Jan', '25%'], ['Feb', '75%']])
  })

  it('draws a negative value down from zero', async () => {
    await chart({ series: [{ name: 'Change', points: [{ x: 'Jan', y: -10 }, { x: 'Feb', y: 10 }] }] })
    expect($$('.weft-chart__y span').map((s) => s.textContent)).toEqual(['10', '5', '0', '-5', '-10'])
    // Zero is half way down: Jan hangs from it, Feb stands on it.
    expect(bars()).toEqual(['M7.5 100H42.5V50H7.5ZM57.5 0H92.5V50H57.5Z'])
  })

  it('puts series side by side in a band, or one on the other when stacked, the scale holding the totals', async () => {
    const series = [
      { name: 'Online', points: [{ x: 'Jan', y: 10 }] },
      { name: 'Store', points: [{ x: 'Jan', y: 30 }] },
    ]
    await chart({ series })
    // 0 to 30 in tens; one band of 100, its 70 shared by two bars.
    expect(bars()).toEqual(['M15 66.67H50V100H15Z', 'M50 0H85V100H50Z'])
    expect($$('.weft-chart__legend li').map((li) => li.textContent)).toEqual(['Online', 'Store'])
    unmount!()
    await chart({ series, stacked: true })
    // 0 to 40: Online from the floor to 10, Store on it up to 40.
    expect($$('.weft-chart__y span')[0]!.textContent).toBe('40')
    expect(bars()).toEqual(['M15 75H85V100H15Z', 'M15 0H85V75H15Z'])
  })

  it('leaves no bar where a series has no value, and says "No data" with none at all', async () => {
    await chart({
      series: [
        { name: 'Online', points: [{ x: 'Jan', y: 10 }, { x: 'Feb', y: NaN }] },
        { name: 'Store', points: [{ x: 'Feb', y: 10 }] },
      ],
    })
    expect(bars()).toEqual(['M7.5 0H25V100H7.5Z', 'M75 0H92.5V100H75Z'])
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Jan10', 'Feb10'])
    unmount!()
    await chart({ series: [{ name: 'Online', points: [] }] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
    expect(bars()).toEqual([])
  })

  it('shows a category with the arrow keys or a press, and says it; no crosshair or dots', async () => {
    await chart()
    svg().focus()
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Jan: Orders 10')
    expect($('.weft-chart__tip').textContent).toContain('Jan')
    expect(document.querySelector('.weft-chart__cross')).toBeNull()
    expect(document.querySelector('.weft-chart__dot')).toBeNull()
    key('End')
    await settle()
    expect(said()).toBe('Feb: Orders 20')
    const plot = boxPlot(400)
    pointer(plot, 'pointerdown', 10, 'touch')
    await settle()
    expect(said()).toBe('Jan: Orders 10')
  })

  it('redraws in place as its data grows', async () => {
    const m = await chart()
    const before = svg()
    ;(m.exposed.grow as (x: string, ys: number[]) => void)('Mar', [40])
    await settle()
    expect(svg()).toBe(before)
    expect($$('tbody tr').length).toBe(3)
    expect($$('.weft-chart__x span').map((s) => s.textContent)).toEqual(['Jan', 'Feb', 'Mar'])
  })

  it('lays the bars on their side when horizontal: a row per category, values along the x axis', async () => {
    await chart({ horizontal: true })
    expect(svg().getAttribute('role')).toBe('img')
    // Rows at 25% and 75% down, 70% of their band thick; 10 of 20 reaches half way across.
    expect(bars()).toEqual(['M0 7.5H50V42.5H0ZM0 57.5H100V92.5H0Z'])
    expect($$('.weft-bars__names span').map((s) => s.textContent)).toEqual(['Jan', 'Feb'])
    expect($$('.weft-bars__ticks span').map((s) => [s.textContent, s.style.left])).toEqual([['0', '0%'], ['5', '25%'], ['10', '50%'], ['15', '75%'], ['20', '100%']])
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Jan10', 'Feb20'])
    // The rows read down: the down arrow steps, and a press picks the row under it.
    svg().focus()
    key('ArrowDown')
    await settle()
    expect(said()).toBe('Jan: Orders 10')
    key('ArrowDown')
    await settle()
    expect(said()).toBe('Feb: Orders 20')
    const plot = $('.weft-chart__plot')
    plot.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height: 200, right: 400, bottom: 200, x: 0, y: 0, toJSON() {} }) as DOMRect
    plot.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, clientX: 200, clientY: 20, pointerType: 'touch' }))
    await settle()
    expect(said()).toBe('Jan: Orders 10')
  })

  it('keeps its table in a clipped box, upright and lying, so a long name cannot widen the page', async () => {
    for (const horizontal of [false, true]) {
      await chart({ horizontal })
      expect($('caption').closest('table')!.className).toBe('')
      expect($('caption').closest('table')!.parentElement!.className).toBe('weft-chart__data weft-visually-hidden')
      unmount!()
      unmount = undefined
    }
  })

  it('stacks mixed signs from zero, upright and lying: a negative never inside a positive', async () => {
    const series = [
      { name: 'Revenue', points: [{ x: 'Jan', y: 8 }] },
      { name: 'Returns', points: [{ x: 'Jan', y: -2 }] },
    ]
    await chart({ series, stacked: true })
    // -2 to 8 in twos: zero is 80% down. Revenue stands on it, Returns hangs from it.
    expect(bars()).toEqual(['M15 0H85V80H15Z', 'M15 100H85V80H15Z'])
    unmount!()
    await chart({ series, stacked: true, horizontal: true })
    // Zero is 20% across: Revenue to its right, Returns to its left.
    expect(bars()).toEqual(['M20 15H100V85H20Z', 'M0 15H20V85H0Z'])
  })

  it('stacks along the row when horizontal and stacked, and draws negatives to the left of zero', async () => {
    await chart({
      horizontal: true,
      stacked: true,
      series: [
        { name: 'Online', points: [{ x: 'Jan', y: 10 }] },
        { name: 'Store', points: [{ x: 'Jan', y: 30 }] },
      ],
    })
    expect(bars()).toEqual(['M0 15H25V85H0Z', 'M25 15H100V85H25Z'])
    unmount!()
    await chart({ horizontal: true, series: [{ name: 'Change', points: [{ x: 'Jan', y: -10 }, { x: 'Feb', y: 10 }] }] })
    // Zero is half way across.
    expect(bars()).toEqual(['M0 7.5H50V42.5H0ZM50 57.5H100V92.5H50Z'])
  })
})
