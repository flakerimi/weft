import { afterEach, describe, expect, it } from 'vitest'
import DonutCases from '../fixtures/charts/DonutCases.vue'
import { mount } from '../mount.ts'
import { $, $$, key, reset, settle } from '../overlays/helpers.ts'

let unmount: (() => void) | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  reset()
})
async function chart(props: Record<string, unknown> = {}) {
  const m = mount(DonutCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const svg = () => $<SVGSVGElement>('svg.weft-chart__svg')
const slices = () => $$('path.weft-donut__slice').map((p) => p.getAttribute('d'))
const said = () => $('.weft-chart__said').textContent

describe('DonutChart', () => {
  it('is an image named by its label, with a hidden table of its parts and the key hint', async () => {
    await chart()
    expect(svg().getAttribute('role')).toBe('img')
    expect(svg().getAttribute('aria-label')).toBe('Orders by channel')
    expect(svg().getAttribute('tabindex')).toBe('0')
    expect($('caption').textContent).toBe('Orders by channel')
    expect($$('tbody tr').map((tr) => $$('th, td', tr).map((c) => c.textContent))).toEqual([['Online', '75', '75%'], ['Store', '25', '25%']])
    expect(document.getElementById(svg().getAttribute('aria-describedby')!)!.textContent).toBe('Use the arrow keys to move between points.')
  })

  it('draws a slice per part, from the top, clockwise, summing to the circle', async () => {
    await chart()
    // Three quarters, from the top round to the left; then the last quarter back to the top.
    // Past half the ring a slice is two arcs through its middle, so its ends can never meet.
    expect(slices()).toEqual(['M50 8A42 42 0 0 1 79.7 79.7A42 42 0 0 1 8 50', 'M8 50A42 42 0 0 1 50 8'])
    expect($$('path.weft-donut__slice').map((p) => p.dataset.series)).toEqual(['1', '2'])
    // One part alone is the whole ring: two half circles, since an arc to its own start draws nothing.
    unmount!()
    await chart({ items: [{ label: 'All', value: 5 }] })
    expect(slices()).toEqual(['M50 8A42 42 0 0 1 50 92A42 42 0 0 1 50 8'])
  })

  it('names each part with its value and its share, and the total in the middle', async () => {
    await chart({ total: '100 orders' })
    expect($$('.weft-donut__legend li').map((li) => li.textContent)).toEqual(['Online7575%', 'Store2525%'])
    expect($('.weft-donut__total').textContent).toBe('100 orders')
    unmount!()
    await chart()
    expect(document.querySelector('.weft-donut__total')).toBeNull()
  })

  it('draws and names a part under one percent, not dropping it', async () => {
    await chart({ items: [{ label: 'Most', value: 999 }, { label: 'Rare', value: 1 }] })
    expect(slices().length).toBe(2)
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Most99999.9%', 'Rare10.1%'])
  })

  it('keeps both slices of a ring one part all but fills, whatever the ratio, and words the shares as such', async () => {
    for (const big of [999_999, 99_999_999]) {
      await chart({ items: [{ label: 'Most', value: big }, { label: 'Rare', value: 1 }] })
      const ds = slices()
      expect(ds.length).toBe(2)
      for (const d of ds) {
        // No arc starts and ends on one point: each move is to somewhere else.
        const points = [...d!.matchAll(/(-?[\d.]+) (-?[\d.]+)(?=A|$)/g)].map((m) => `${m[1]} ${m[2]}`)
        for (let i = 1; i < points.length; i++) expect(points[i], d!).not.toBe(points[i - 1])
      }
      // Over half the ring is two arcs through its middle.
      expect(ds[0]!.match(/A/g)!.length).toBe(2)
      expect($$('tbody tr').map((tr) => $$('td', tr)[1]!.textContent)).toEqual(['>99.9%', '<0.1%'])
      unmount!()
      unmount = undefined
    }
  })

  it('gives a tiny part its own stretch of the ring wherever it comes, the next slice starting where it ends', async () => {
    const ends = (d: string) => {
      const points = [...d.matchAll(/(-?[\d.]+) (-?[\d.]+)(?=A|$)/g)].map((m) => `${m[1]} ${m[2]}`)
      return [points[0]!, points.at(-1)!]
    }
    for (const items of [
      [{ label: 'Rare', value: 1 }, { label: 'Most', value: 99_999_999 }],
      [{ label: 'Most', value: 99_999_999 }, { label: 'Rare', value: 1 }],
      [{ label: 'A', value: 1 }, { label: 'B', value: 1 }, { label: 'Most', value: 99_999_999 }],
    ]) {
      await chart({ items })
      const ds = slices() as string[]
      // Each slice starts where the one before it ends, and the last ends at the top: none lies on another.
      for (let i = 1; i < ds.length; i++) expect(ends(ds[i]!)[0], JSON.stringify(items)).toBe(ends(ds[i - 1]!)[1])
      expect(ends(ds.at(-1)!)[1]).toBe('50 8')
      // And each has a length: it starts and ends on two points.
      for (const d of ds) expect(ends(d)[0] === ends(d)[1] && d.match(/A/g)!.length === 1, d).toBe(false)
      unmount!()
      unmount = undefined
    }
  })

  it('says "No data" for no parts, a zero total, or nothing finite, and draws nothing', async () => {
    for (const items of [[], [{ label: 'A', value: 0 }], [{ label: 'A', value: NaN }, { label: 'B', value: -3 }]]) {
      await chart({ items })
      expect($('.weft-chart__empty').textContent).toBe('No data')
      expect(slices()).toEqual([])
      expect(document.querySelector('table')).toBeNull()
      unmount!()
      unmount = undefined
    }
  })

  it('leaves a part that is not a positive finite number out of the ring, and keeps it in the table', async () => {
    await chart({ items: [{ label: 'Online', value: 3 }, { label: 'Lost', value: NaN }, { label: 'Store', value: 1 }] })
    expect(slices()).toEqual(['M50 8A42 42 0 0 1 79.7 79.7A42 42 0 0 1 8 50', 'M8 50A42 42 0 0 1 50 8'])
    // Each part keeps its place's colour, so a part that comes back takes its own again.
    expect($$('path.weft-donut__slice').map((p) => p.dataset.series)).toEqual(['1', '3'])
    expect($$('tbody tr').map((tr) => tr.textContent)).toEqual(['Online375%', 'Lost', 'Store125%'])
  })

  it('moves between parts with the arrow keys or a press, marks the one shown, and says it', async () => {
    await chart()
    svg().focus()
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Online: 75, 75%')
    expect($$('path.weft-donut__slice').map((p) => p.hasAttribute('data-active'))).toEqual([true, false])
    key('ArrowRight')
    await settle()
    expect(said()).toBe('Store: 25, 25%')
    key('Escape')
    await settle()
    expect($$('path.weft-donut__slice').some((p) => p.hasAttribute('data-active'))).toBe(false)
    $$('path.weft-donut__slice')[1]!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }))
    await settle()
    expect(said()).toBe('Store: 25, 25%')
  })

  it('marks and says a part when its name beside the ring is pressed, so a slice too thin to press can be chosen', async () => {
    await chart({ items: [{ label: 'Most', value: 99_999_999 }, { label: 'Rare', value: 1 }, { label: 'None', value: 0 }] })
    const rows = $$('.weft-donut__legend li')
    const press = (el: Element, type = 'pointerdown', pointerType = 'touch') => el.dispatchEvent(new PointerEvent(type, { bubbles: true, pointerType }))
    press(rows[1]!)
    await settle()
    expect(said()).toBe('Rare: 1, <0.1%')
    expect($$('path.weft-donut__slice').map((p) => p.hasAttribute('data-active'))).toEqual([false, true])
    expect(rows.map((li) => li.hasAttribute('data-active'))).toEqual([false, true, false])
    // On touch the mark stays when the finger lifts; a part with no slice has nothing to mark.
    press($('.weft-donut__legend'), 'pointerleave')
    press(rows[2]!)
    await settle()
    expect(said()).toBe('Rare: 1, <0.1%')
    expect(rows.map((li) => li.hasAttribute('data-active'))).toEqual([false, true, false])
    // A mouse over a name marks its part quietly, and the mark goes when it leaves the names.
    press(rows[0]!, 'pointerenter', 'mouse')
    await settle()
    expect($$('path.weft-donut__slice').map((p) => p.hasAttribute('data-active'))).toEqual([true, false])
    expect(said()).toBe('Rare: 1, <0.1%')
    press($('.weft-donut__legend'), 'pointerleave', 'mouse')
    await settle()
    expect($$('path.weft-donut__slice').some((p) => p.hasAttribute('data-active'))).toBe(false)
    // The names stay out of the accessibility tree: the table has the data, and the keys move the mark.
    expect($('.weft-donut__legend').getAttribute('aria-hidden')).toBe('true')
  })

  it('keeps the part a name was pressed for when the press takes focus from the ring', async () => {
    // Keys first, then a finger on a name: the browser blurs the ring as the
    // finger lifts (pointerdown, pointerup, mousedown, blur), and that blur
    // must not clear the part the press just chose.
    await chart()
    svg().focus()
    key('Home')
    await settle()
    expect(said()).toBe('Online: 75, 75%')
    $$('.weft-donut__legend li')[1]!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }))
    svg().blur()
    await settle()
    expect(said()).toBe('Store: 25, 25%')
    expect($$('path.weft-donut__slice').map((p) => p.hasAttribute('data-active'))).toEqual([false, true])
    // Leaving the ring by the keyboard still clears it, the next time too.
    svg().focus()
    key('End')
    await settle()
    svg().blur()
    await settle()
    expect(said()).toBe('')
    expect($$('path.weft-donut__slice').some((p) => p.hasAttribute('data-active'))).toBe(false)
    // And a press on a name with the ring unfocused leaves no debt: a later focus and blur clears.
    $$('.weft-donut__legend li')[0]!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }))
    await settle()
    svg().focus()
    svg().blur()
    await settle()
    expect($$('path.weft-donut__slice').some((p) => p.hasAttribute('data-active'))).toBe(false)
  })

  it('keeps its table in a clipped box, so a long name cannot widen the page', async () => {
    // A table takes the width of its text whatever width it is given: the
    // box round it is what is one pixel wide and cuts it off.
    await chart()
    expect($('caption').closest('table')!.className).toBe('')
    expect($('caption').closest('table')!.parentElement!.className).toBe('weft-chart__data weft-visually-hidden')
  })

  it('redraws in place as a part changes', async () => {
    const m = await chart()
    const before = svg()
    ;(m.exposed.set as (i: number, v: number) => void)(1, 75)
    await settle()
    expect(svg()).toBe(before)
    // Half and half now.
    expect(slices()).toEqual(['M50 8A42 42 0 0 1 50 92', 'M50 92A42 42 0 0 1 50 8'])
  })
})
