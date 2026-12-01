import { afterEach, describe, expect, it } from 'vitest'
import LineCases from '../fixtures/charts/LineCases.vue'
import { mount } from '../mount.ts'
import { installResizeObserver } from '../resize-observer.ts'
import { $, $$, key, reset, settle } from '../overlays/helpers.ts'
import { boxPlot, pointer } from './helpers.ts'

let unmount: (() => void) | undefined
let ro: ReturnType<typeof installResizeObserver> | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  ro?.restore()
  ro = undefined
  reset()
})
async function chart(props: Record<string, unknown> = {}) {
  const m = mount(LineCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const svg = () => $<SVGSVGElement>('svg.weft-chart__svg')
const tip = () => $('.weft-chart__tip')
const said = () => $('.weft-chart__said').textContent

describe('LineChart', () => {
  it('is an image named by its label, which takes focus', async () => {
    await chart()
    expect(svg().getAttribute('role')).toBe('img')
    expect(svg().getAttribute('aria-label')).toBe('Sales by month')
    expect(svg().getAttribute('tabindex')).toBe('0')
  })

  it('tells a screen reader that the arrow keys move between points (M7)', async () => {
    await chart()
    const hint = document.getElementById(svg().getAttribute('aria-describedby')!)!
    expect(hint.textContent).toBe('Use the arrow keys to move between points.')
    expect(hint.classList.contains('weft-visually-hidden')).toBe(true)
  })

  it('carries a hidden table of its data: a row per month, a column per series', async () => {
    await chart()
    const table = $('.weft-chart__data.weft-visually-hidden > table')
    expect($('caption', table).textContent).toBe('Sales by month')
    expect($$('thead th', table).map((th) => [th.getAttribute('scope'), th.textContent])).toEqual([
      ['col', 'Online'],
      ['col', 'Store'],
    ])
    expect($$('tbody tr', table).map((tr) => [...tr.children].map((c) => `${c.tagName}:${c.textContent}`))).toEqual([
      ['TH:Jan', 'TD:12', 'TD:4'],
      ['TH:Feb', 'TD:18', 'TD:6'],
      ['TH:Mar', 'TD:9', 'TD:7'],
      ['TH:Apr', 'TD:15', 'TD:5'],
    ])
  })

  it('draws a line per series in its own colour, over round ticks, with a legend', async () => {
    await chart()
    const lines = $$('path.weft-chart__line')
    expect(lines.map((l) => l.getAttribute('data-series'))).toEqual(['1', '2'])
    // 0 to 20 in fives: Jan's 12 is 40% down from the top.
    expect(lines[0]!.getAttribute('d')).toBe('M0 40L33.33 10L66.67 55L100 25')
    expect($$('.weft-chart__y span').map((s) => s.textContent)).toEqual(['20', '15', '10', '5', '0'])
    expect($$('.weft-chart__x span').map((s) => s.textContent)).toEqual(['Jan', 'Feb', 'Mar', 'Apr'])
    expect($$('.weft-chart__legend li').map((li) => [li.dataset.series, li.textContent])).toEqual([
      ['1', 'Online'],
      ['2', 'Store'],
    ])
  })

  it('has no legend for one series: its label names it', async () => {
    await chart({ one: true })
    expect($('.weft-chart__legend')).toBeNull()
  })

  it('draws its "No data" state with no points', async () => {
    await chart({ series: [{ name: 'Online', points: [] }] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
    expect($$('path.weft-chart__line')).toEqual([])
    expect($('table')).toBeNull()
    expect(svg().getAttribute('aria-label')).toBe('Sales by month')
  })

  it('moves the tooltip with the arrow keys, and says where it is', async () => {
    await chart()
    svg().focus()
    expect(tip()).toBeNull()
    key('ArrowRight')
    await settle()
    expect(tip().textContent).toContain('Jan')
    expect($$('.weft-chart__tip li').map((li) => li.textContent)).toEqual(['Online12', 'Store4'])
    expect(said()).toBe('Jan: Online 12, Store 4')
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Feb: Online 18, Store 6')
    expect($('.weft-chart__cross').style.left).toBe('33.33%')
    expect($$('.weft-chart__dot').map((d) => d.style.top)).toEqual(['10%', '70%'])
    key('End')
    await settle()
    expect(said()).toBe('Apr: Online 15, Store 5')
    // At the last point the tooltip turns to the left, so it stays inside the chart.
    expect(tip().dataset.side).toBe('start')
    expect(key('ArrowRight').defaultPrevented).toBe(true)
    await settle()
    expect(said()).toBe('Apr: Online 15, Store 5')
    key('Home')
    await settle()
    expect(said()).toBe('Jan: Online 12, Store 4')
    expect(tip().dataset.side).toBe('end')
    key('Escape')
    await settle()
    expect(tip()).toBeNull()
    key('ArrowLeft')
    await settle()
    expect(said()).toBe('Apr: Online 15, Store 5')
    svg().dispatchEvent(new FocusEvent('blur'))
    await settle()
    expect(tip()).toBeNull()
  })

  it('shows the nearest point under a pointer, and hides it when the pointer leaves', async () => {
    await chart()
    const plot = boxPlot(400)
    pointer(plot, 'pointermove', 250)
    await settle()
    // 250 of 400 px is 62.5%: Mar, at 66.67%, is nearest.
    expect(tip().textContent).toContain('Mar')
    pointer(plot, 'pointerleave', 250)
    await settle()
    expect(tip()).toBeNull()
  })

  it('on touch, shows the point a press lands on, and keeps it when the finger lifts', async () => {
    await chart()
    const plot = boxPlot(400)
    pointer(plot, 'pointerdown', 10, 'touch')
    await settle()
    expect(tip().textContent).toContain('Jan')
    pointer(plot, 'pointerleave', 10, 'touch')
    await settle()
    expect(tip().textContent).toContain('Jan')
    // A scroll takes the touch: the tooltip goes.
    pointer(plot, 'pointercancel', 10, 'touch')
    await settle()
    expect(tip()).toBeNull()
  })

  it('says a point when the user moves to it, not each time live data slides under it (I3)', async () => {
    const m = await chart()
    svg().focus()
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Jan: Online 12, Store 4')
    ;(m.exposed.slide as (x: string, ys: number[]) => void)('May', [30, 8])
    await settle()
    // The tooltip follows the data: its first point is Feb now.
    expect(tip().textContent).toContain('Feb')
    // Nothing new is said until the user moves.
    expect(said()).toBe('Jan: Online 12, Store 4')
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Mar: Online 9, Store 7')
    // A mouse crossing the plot says nothing; a press does.
    const plot = boxPlot()
    pointer(plot, 'pointermove', 2)
    await settle()
    expect(said()).toBe('Mar: Online 9, Store 7')
    pointer(plot, 'pointerdown', 2)
    await settle()
    expect(said()).toBe('Feb: Online 18, Store 6')
  })

  it('redraws in place as its data grows, without remounting', async () => {
    const m = await chart()
    const before = svg()
    const line = $('path.weft-chart__line')
    ;(m.exposed.grow as (x: string, ys: number[]) => void)('May', [30, 8])
    await settle()
    expect(svg()).toBe(before)
    expect($('path.weft-chart__line')).toBe(line)
    // 0 to 30 now: May's 30 at the top, at the right.
    expect(line.getAttribute('d')).toMatch(/L100 0$/)
    expect($$('tbody tr').length).toBe(5)
    expect($$('.weft-chart__y span').map((s) => s.textContent)).toEqual(['30', '20', '10', '0'])
    expect($$('.weft-chart__x span').map((s) => s.textContent)).toEqual(['Jan', 'Feb', 'Mar', 'Apr', 'May'])
  })

  it('draws NaN, Infinity and an invalid Date as gaps, and a series of nothing else as "No data"', async () => {
    await chart({ series: [{ name: 'Online', points: [{ x: 'Jan', y: 4 }, { x: 'Feb', y: NaN }, { x: 'Mar', y: Infinity }, { x: 'Apr', y: 8 }] }] })
    expect($('path.weft-chart__line').getAttribute('d')).not.toMatch(/NaN|Infinity/)
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Jan4', 'Feb', 'Mar', 'Apr8'])
    svg().focus()
    key('ArrowRight')
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Feb: ')
    unmount!()
    await chart({ series: [{ name: 'Online', points: [{ x: new Date('nonsense'), y: 1 }, { x: 'Feb', y: -Infinity }] }] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
  })

  it('marks a single point, and a point alone between gaps, which a line alone would not draw', async () => {
    await chart({ series: [{ name: 'Online', points: [{ x: 'Jan', y: 10 }] }] })
    expect($$('path.weft-chart__point').map((p) => [p.dataset.series, p.getAttribute('d')])).toEqual([['1', 'M50 0L50 0']])
    unmount!()
    await chart({ series: [{ name: 'Online', points: [{ x: 'Jan', y: 10 }, { x: 'Feb', y: NaN }, { x: 'Mar', y: 20 }, { x: 'Apr', y: 15 }] }] })
    expect($$('path.weft-chart__point').map((p) => p.getAttribute('d'))).toEqual(['M0 100L0 100'])
  })

  it('takes the width class of its own box, for its CSS', async () => {
    ro = installResizeObserver()
    await chart()
    const root = $('.weft-chart')
    ro.report(root, 390)
    await settle()
    expect(root.dataset.width).toBe('narrow')
    ro.report(root, 800)
    await settle()
    expect(root.dataset.width).toBe('regular')
  })
})
