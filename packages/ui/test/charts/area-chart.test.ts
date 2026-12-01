import { afterEach, describe, expect, it } from 'vitest'
import AreaCases from '../fixtures/charts/AreaCases.vue'
import { mount } from '../mount.ts'
import { $, $$, key, reset, settle } from '../overlays/helpers.ts'

let unmount: (() => void) | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  reset()
})
async function chart(props: Record<string, unknown> = {}) {
  const m = mount(AreaCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const svg = () => $<SVGSVGElement>('svg.weft-chart__svg')
const d = (sel: string) => $$(sel).map((p) => p.getAttribute('d'))

describe('AreaChart', () => {
  it('is an image named by its label, with a hidden table of its data', async () => {
    await chart()
    expect(svg().getAttribute('role')).toBe('img')
    expect(svg().getAttribute('aria-label')).toBe('Accounts by quarter')
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Q14020', 'Q26030', 'Q35045'])
  })

  it('fills each series down to zero, under its line, the scale starting at zero', async () => {
    await chart({ series: [{ name: 'Paid', points: [{ x: 'Q1', y: 40 }, { x: 'Q2', y: 87 }] }] })
    expect($$('.weft-chart__y span').at(-1)!.textContent).toBe('0')
    // 0 to 100 in twenties: 40 is 60% down, 87 is 13% down; the area closes along the bottom.
    expect(d('path.weft-chart__area')).toEqual(['M0 60L100 13L100 100L0 100Z'])
    expect(d('path.weft-chart__line')).toEqual(['M0 60L100 13'])
    expect($('path.weft-chart__area').dataset.series).toBe('1')
  })

  it('leaves a gap where a series has no value, stacked or not, never a fall to zero (M1)', async () => {
    const series = [
      { name: 'Paid', points: [{ x: 'Q1', y: 40 }, { x: 'Q2', y: 40 }, { x: 'Q3', y: 40 }, { x: 'Q4', y: 40 }] },
      { name: 'Free', points: [{ x: 'Q1', y: 20 }, { x: 'Q2', y: 20 }, { x: 'Q4', y: 20 }] },
    ]
    await chart({ series })
    // Free has Q1 and Q2, then Q4 alone: one area over Q1 to Q2, and nothing drawn down to zero at Q3.
    const free = d('path.weft-chart__area')[1]!
    expect(free).toBe('M0 50L33.33 50L33.33 100L0 100Z')
    expect(d('path.weft-chart__line')[1]).toBe('M0 50L33.33 50M100 50')
    unmount!()
    await chart({ series, stacked: true })
    // Stacked, Paid is whole and Free on top of it has the same gap at Q3.
    expect(d('path.weft-chart__area')[1]).not.toContain('66.67')
    expect(d('path.weft-chart__line')[1]).toMatch(/^M0 [\d.]+L33\.33 [\d.]+M100 [\d.]+$/)
  })

  it('draws each line over a halo in the colour of the ground, so it reads over the fill of another series (M3)', async () => {
    await chart()
    const paths = Array.from(document.querySelectorAll('svg.weft-chart__svg path'))
    const kinds = paths.map((p) => p.getAttribute('class')).filter((k) => k !== 'weft-chart__grid' && k !== 'weft-chart__point')
    // Both areas, then for each series its halo and its line.
    expect(kinds).toEqual(['weft-chart__area', 'weft-chart__area', 'weft-chart__halo', 'weft-chart__line', 'weft-chart__halo', 'weft-chart__line'])
    expect(d('path.weft-chart__halo')).toEqual(d('path.weft-chart__line'))
  })

  it('overlaps the series unless stacked: each from zero', async () => {
    await chart()
    // 0 to 60 in twenties.
    expect(d('path.weft-chart__area')).toEqual(['M0 33.33L50 0L100 16.67L100 100L50 100L0 100Z', 'M0 66.67L50 50L100 25L100 100L50 100L0 100Z'])
  })

  it('stacked, sits each series on the ones before it, the scale holding the totals', async () => {
    await chart({ stacked: true })
    // Totals 60, 90, 95: 0 to 100 in twenties.
    expect($$('.weft-chart__y span').map((s) => s.textContent)).toEqual(['100', '80', '60', '40', '20', '0'])
    const [paid, free] = d('path.weft-chart__area')
    expect(paid).toBe('M0 60L50 40L100 50L100 100L50 100L0 100Z')
    // Free's band runs from Paid's top to the total.
    expect(free).toBe('M0 40L50 10L100 5L100 50L50 40L0 60Z')
    // The tooltip says each series' own value, its point at the top of its band.
    svg().focus()
    key('ArrowRight')
    await settle()
    expect($('.weft-chart__said').textContent).toBe('Q1: Paid 40, Free 20')
    expect($$('.weft-chart__dot').map((p) => p.style.top)).toEqual(['60%', '40%'])
  })

  it('draws NaN and Infinity as gaps, stacked too, and never NaN in a path', async () => {
    await chart({ stacked: true, series: [{ name: 'Paid', points: [{ x: 'Q1', y: 40 }, { x: 'Q2', y: NaN }] }, { name: 'Free', points: [{ x: 'Q1', y: Infinity }, { x: 'Q2', y: 10 }] }] })
    for (const p of $$('path')) expect(p.getAttribute('d')).not.toMatch(/NaN|Infinity/)
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Q140', 'Q210'])
  })

  it('marks a single point', async () => {
    await chart({ series: [{ name: 'Paid', points: [{ x: 'Q1', y: 40 }] }] })
    expect($$('path.weft-chart__point').map((p) => p.getAttribute('d'))).toEqual(['M50 0L50 0'])
  })

  it('draws its "No data" state with no points', async () => {
    await chart({ series: [] })
    expect($('.weft-chart__empty').textContent).toBe('No data')
    expect($$('path.weft-chart__area')).toEqual([])
  })

  it('redraws in place as its data grows', async () => {
    const m = await chart({ stacked: true })
    const area = $('path.weft-chart__area')
    ;(m.exposed.grow as (x: string, ys: number[]) => void)('Q4', [70, 50])
    await settle()
    expect($('path.weft-chart__area')).toBe(area)
    expect($$('tbody tr').length).toBe(4)
    // A total of 120 now: 0 to 125 in twenty-fives.
    expect($$('.weft-chart__y span')[0]!.textContent).toBe('125')
  })
})
