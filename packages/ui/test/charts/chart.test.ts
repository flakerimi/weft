// chart.ts: the arithmetic every chart shares, with no component around it.
import { describe, expect, it } from 'vitest'
import { cartesian, linePath, areaPath, nearest, niceTicks, pickTicks, pointPath, type ChartSeries } from '../../src/charts/chart.ts'

describe('niceTicks', () => {
  it('chooses round numbers, at most six of them, covering the data', () => {
    expect(niceTicks(0, 87)).toEqual([0, 20, 40, 60, 80, 100])
    expect(niceTicks(1234, 98765)).toEqual([0, 20000, 40000, 60000, 80000, 100000])
    expect(niceTicks(0.1, 0.83)).toEqual([0, 0.2, 0.4, 0.6, 0.8, 1])
    expect(niceTicks(40, 87)).toEqual([40, 50, 60, 70, 80, 90])
  })

  it('takes negatives as they come, crossing zero on a tick', () => {
    expect(niceTicks(-13, 42)).toEqual([-20, 0, 20, 40, 60])
    expect(niceTicks(-90, -10)).toEqual([-100, -80, -60, -40, -20, 0])
  })

  it('never gives more than it is asked for, and always at least two', () => {
    for (const [lo, hi] of [[0, 1], [0, 7], [3, 1001], [-5.5, 5.5], [0.001, 0.0097], [17, 23], [0, 1e9]] as const) {
      for (const most of [3, 4, 5, 6]) {
        const ticks = niceTicks(lo, hi, most)
        expect(ticks.length, `${lo}..${hi} in ${most}`).toBeLessThanOrEqual(most)
        expect(ticks.length).toBeGreaterThanOrEqual(2)
        expect(ticks[0]).toBeLessThanOrEqual(lo)
        expect(ticks.at(-1)).toBeGreaterThanOrEqual(hi)
        // Evenly spaced, by a step of 1, 2, 2.5 or 5 times a power of ten.
        const step = ticks[1]! - ticks[0]!
        const mantissa = step / 10 ** Math.floor(Math.log10(step))
        expect([1, 2, 2.5, 5, 10].some((m) => Math.abs(m - mantissa) < 1e-9), `step ${step}`).toBe(true)
      }
    }
  })

  it('draws a single value from zero, and nothing at all from 0 to 1', () => {
    expect(niceTicks(5, 5)).toEqual([0, 1, 2, 3, 4, 5])
    expect(niceTicks(-3, -3)).toEqual([-3, -2, -1, 0])
    expect(niceTicks(0, 0)).toEqual([0, 0.2, 0.4, 0.6, 0.8, 1])
  })
})

describe('pickTicks', () => {
  it('keeps the first and the last, and spaces the rest evenly', () => {
    expect(pickTicks(3, 7)).toEqual([0, 1, 2])
    expect(pickTicks(12, 7)).toEqual([0, 2, 4, 6, 7, 9, 11])
    expect(pickTicks(100, 4)).toEqual([0, 33, 66, 99])
    expect(pickTicks(1, 7)).toEqual([0])
    expect(pickTicks(0, 7)).toEqual([])
  })
})

describe('nearest', () => {
  it('finds the position closest to a point, the earlier on a tie', () => {
    expect(nearest([0, 25, 50, 75, 100], 30)).toBe(1)
    expect(nearest([0, 25, 50, 75, 100], 37.5)).toBe(1)
    expect(nearest([0, 25, 50, 75, 100], -10)).toBe(0)
    expect(nearest([0, 25, 50, 75, 100], 140)).toBe(4)
    expect(nearest([], 10)).toBe(-1)
  })
})

describe('paths', () => {
  it('draws a line through each point, breaking where a value is missing', () => {
    expect(linePath([0, 50, 100], [10, 20.123, 30])).toBe('M0 10L50 20.12L100 30')
    expect(linePath([0, 25, 50, 75], [10, undefined, 30, 40])).toBe('M0 10M50 30L75 40')
  })

  it('closes an area between its top and its bottom', () => {
    expect(areaPath([0, 50, 100], [10, 20, 30], [100, 100, 100])).toBe('M0 10L50 20L100 30L100 100L50 100L0 100Z')
  })
})

describe('pointPath', () => {
  it('marks each point with no neighbour, which a line cannot draw', () => {
    expect(pointPath([50], [40])).toBe('M50 40L50 40')
    expect(pointPath([0, 25, 50, 75, 100], [10, undefined, 30, 40, undefined])).toBe('M0 10L0 10')
    expect(pointPath([0, 50, 100], [10, 20, 30])).toBe('')
  })
})

describe('cartesian', () => {
  const sales: ChartSeries[] = [
    { name: 'Online', points: [{ x: 'Jan', y: 12 }, { x: 'Feb', y: 18 }, { x: 'Mar', y: 9 }] },
    { name: 'Store', points: [{ x: 'Jan', y: 4 }, { x: 'Mar', y: 7 }] },
  ]

  it('puts categories evenly, in the order they first come', () => {
    const m = cartesian(sales, { locale: 'en-US' })
    expect(m.keys).toEqual(['Jan', 'Feb', 'Mar'])
    expect(m.at).toEqual([0, 50, 100])
    expect(m.values).toEqual([[12, 4], [18, undefined], [9, 7]])
  })

  it('keeps categories in each series\' own order when one series lacks some (I2)', () => {
    const c = cartesian(
      [
        { name: 'A', points: [{ x: 'Tue', y: 1 }, { x: 'Wed', y: 2 }] },
        { name: 'B', points: [{ x: 'Mon', y: 3 }, { x: 'Tue', y: 4 }, { x: 'Thu', y: 5 }] },
      ],
      { locale: 'en' },
    )
    expect(c.keys).toEqual(['Mon', 'Tue', 'Wed', 'Thu'])
    expect(c.rows.map((r) => r.x)).toEqual(['Mon', 'Tue', 'Wed', 'Thu'])
    // A category no other series places goes after the one before it in its own series.
    const d = cartesian(
      [
        { name: 'A', points: [{ x: 'a', y: 1 }, { x: 'c', y: 1 }] },
        { name: 'B', points: [{ x: 'a', y: 1 }, { x: 'b', y: 1 }, { x: 'c', y: 1 }] },
      ],
      { locale: 'en' },
    )
    expect(d.keys).toEqual(['a', 'b', 'c'])
  })

  it('keeps every series\' order at once, three series or more, and never hangs on series that disagree', () => {
    const of = (name: string, xs: string[], ys?: number[]) => ({ name, points: xs.map((x, i) => ({ x, y: ys ? ys[i]! : 1 })) })
    // Codex's case: A and B each skip a day, and C has all four rising.
    const c = cartesian([of('A', ['Mon', 'Wed']), of('B', ['Tue', 'Thu']), of('C', ['Mon', 'Tue', 'Wed', 'Thu'], [1, 2, 3, 4])], { locale: 'en' })
    expect(c.keys).toEqual(['Mon', 'Tue', 'Wed', 'Thu'])
    expect(c.values.map((row) => row[2])).toEqual([1, 2, 3, 4])
    // Unrelated categories come as first seen.
    expect(cartesian([of('A', ['x', 'y']), of('B', ['p', 'q'])], { locale: 'en' }).keys).toEqual(['x', 'y', 'p', 'q'])
    // Series that disagree cannot both be kept: every category is still there, once.
    const d = cartesian([of('A', ['Mon', 'Tue']), of('B', ['Tue', 'Mon', 'Wed'])], { locale: 'en' })
    expect([...d.keys].sort()).toEqual(['Mon', 'Tue', 'Wed'])
  })

  it('keeps the number 1 and the text "1" as two categories (M6)', () => {
    const c = cartesian([{ name: 'A', points: [{ x: 1, y: 10 }, { x: '1', y: 20 }, { x: 'x', y: 30 }] }], { locale: 'en' })
    expect(c.keys).toEqual([1, '1', 'x'])
    expect(c.values.map((r) => r[0])).toEqual([10, 20, 30])
  })

  it('puts numbers and dates by their value, in order', () => {
    const m = cartesian([{ name: 'a', points: [{ x: 10, y: 1 }, { x: 0, y: 2 }, { x: 30, y: 3 }] }], { locale: 'en-US' })
    expect(m.keys).toEqual([0, 10, 30])
    expect(m.at.map((a) => Math.round(a * 100) / 100)).toEqual([0, 33.33, 100])
    const d = (day: number) => new Date(Date.UTC(2026, 10, day))
    const t = cartesian([{ name: 'a', points: [{ x: d(3), y: 1 }, { x: d(1), y: 2 }, { x: d(2), y: 3 }] }], { locale: 'en-US' })
    expect(t.rows.map((r) => r.x)).toEqual(['Nov 1', 'Nov 2', 'Nov 3'])
  })

  it('labels dates within two days by their hour, and longer spans by their day (M2)', () => {
    const at = (iso: string) => new Date(iso)
    const day = cartesian(
      [{ name: 'A', points: [{ x: at('2026-11-30T22:00:00Z'), y: 1 }, { x: at('2026-11-30T23:00:00Z'), y: 2 }, { x: at('2026-12-01T00:30:00Z'), y: 3 }] }],
      { locale: 'en-US' },
    )
    expect(day.rows.map((r) => r.x)).toEqual(['10:00 PM', '11:00 PM', '12:30 AM'])
    const week = cartesian([{ name: 'A', points: [{ x: at('2026-11-28T00:00:00Z'), y: 1 }, { x: at('2026-12-01T00:00:00Z'), y: 2 }] }], { locale: 'en-US' })
    expect(week.rows.map((r) => r.x)).toEqual(['Nov 28', 'Dec 1'])
  })

  it('writes the table each chart carries: a row per x, a column per series, in the formats given', () => {
    const m = cartesian(sales, { locale: 'en-US', yFormat: (y) => `€${y}`, xFormat: (x) => `${String(x)} 2026` })
    expect(m.columns).toEqual(['Online', 'Store'])
    expect(m.rows).toEqual([
      { x: 'Jan 2026', values: ['€12', '€4'] },
      { x: 'Feb 2026', values: ['€18', ''] },
      { x: 'Mar 2026', values: ['€9', '€7'] },
    ])
  })

  it('scales the values between round ticks, top down', () => {
    const m = cartesian(sales, { locale: 'en-US' })
    expect(m.yTicks.map((t) => t.text)).toEqual(['0', '5', '10', '15', '20'])
    expect(m.yTicks.map((t) => t.at)).toEqual([100, 75, 50, 25, 0])
    expect(m.tops[1]).toEqual([10, undefined])
  })

  it('formats long ticks short, for the locale', () => {
    const m = cartesian([{ name: 'a', points: [{ x: 1, y: 0 }, { x: 2, y: 98765 }] }], { locale: 'en-US' })
    expect(m.yTicks.map((t) => t.text)).toEqual(['0', '20K', '40K', '60K', '80K', '100K'])
    expect(m.rows[1]!.values).toEqual(['98,765'])
  })

  it('stacks: each series sits on the ones before it, and the scale holds the totals', () => {
    const m = cartesian(sales, { locale: 'en-US', stacked: true, zero: true })
    expect(m.yTicks.at(0)!.text).toBe('0')
    expect(m.yTicks.at(-1)!.text).toBe('20')
    // Jan: 12, then 12 + 4 = 16; a missing value adds nothing.
    expect(m.tops[0]).toEqual([40, 20])
    expect(m.tops[1]).toEqual([10, 10])
    expect(m.bottoms[0]).toEqual([100, 40])
    // The table still says each series' own value.
    expect(m.rows[0]!.values).toEqual(['12', '4'])
  })

  it('stacks values of mixed sign each from zero: positives up, negatives down, never one inside another', () => {
    const m = cartesian(
      [
        { name: 'Revenue', points: [{ x: 'Jan', y: 8 }] },
        { name: 'Returns', points: [{ x: 'Jan', y: -3 }] },
        { name: 'Fees', points: [{ x: 'Jan', y: -1 }] },
        { name: 'Tips', points: [{ x: 'Jan', y: 2 }] },
      ],
      { locale: 'en-US', stacked: true },
    )
    // The scale holds both totals: 10 above zero, 4 below.
    expect(m.yTicks.map((t) => t.text)).toEqual(['-5', '0', '5', '10'])
    const y = (v: number) => 100 - ((v + 5) / 15) * 100
    const near = (a: number, b: number) => expect(Math.abs(a - b)).toBeLessThan(0.01)
    // Revenue 0 to 8, Tips on it 8 to 10; Returns 0 to -3, Fees under it -3 to -4.
    near(m.bottoms[0]![0]!, y(0)); near(m.tops[0]![0]!, y(8))
    near(m.bottoms[0]![3]!, y(8)); near(m.tops[0]![3]!, y(10))
    near(m.bottoms[0]![1]!, y(0)); near(m.tops[0]![1]!, y(-3))
    near(m.bottoms[0]![2]!, y(-3)); near(m.tops[0]![2]!, y(-4))
  })

  it('starts at zero when asked, as an area does', () => {
    const m = cartesian([{ name: 'a', points: [{ x: 1, y: 40 }, { x: 2, y: 87 }] }], { locale: 'en-US', zero: true })
    expect(m.yTicks[0]!.text).toBe('0')
  })

  it('marks x labels for the narrow width, one in two, and pins the edges', () => {
    const points = Array.from({ length: 12 }, (_, i) => ({ x: `M${i + 1}`, y: i }))
    const m = cartesian([{ name: 'a', points }], { locale: 'en-US' })
    expect(m.xTicks.map((t) => t.text)).toEqual(['M1', 'M3', 'M5', 'M7', 'M8', 'M10', 'M12'])
    expect(m.xTicks.map((t) => t.narrow)).toEqual([true, false, true, false, true, false, true])
    expect(m.xTicks[0]!.edge).toBe('start')
    expect(m.xTicks.at(-1)!.edge).toBe('end')
    expect(m.xTicks[3]!.edge).toBeUndefined()
  })

  it('is empty with no points, and says so', () => {
    for (const series of [[], [{ name: 'a', points: [] }]]) {
      const m = cartesian(series, { locale: 'en-US' })
      expect(m.empty).toBe(true)
      expect(m.rows).toEqual([])
    }
  })
})

// C2: a value that is not a finite number, or an x that is no valid Date or
// finite number, is a gap: never a hang, never a throw.
describe('values that are not finite numbers', () => {
  it('give round ticks still, and never hang', () => {
    for (const [lo, hi] of [[NaN, 5], [0, NaN], [0, Infinity], [-Infinity, 0], [-1e308, 1e308]] as const) {
      const ticks = niceTicks(lo, hi)
      expect(ticks.length, `${lo}..${hi}`).toBeGreaterThanOrEqual(2)
      for (const t of ticks) expect(Number.isFinite(t), `${lo}..${hi}: ${ticks}`).toBe(true)
    }
    expect(() => niceTicks(1e-120, 3e-120)).not.toThrow()
  })

  it.each([NaN, Infinity, -Infinity])('take a y of %s as a gap: no value, a broken line, an empty cell', (bad) => {
    const m = cartesian([{ name: 'a', points: [{ x: 'Mon', y: 2 }, { x: 'Tue', y: bad }, { x: 'Wed', y: 4 }] }], { locale: 'en-US' })
    expect(m.keys).toEqual(['Mon', 'Tue', 'Wed'])
    expect(m.values).toEqual([[2], [undefined], [4]])
    expect(m.rows.map((r) => r.values[0])).toEqual(['2', '', '4'])
    expect(m.yTicks.every((t) => Number.isFinite(t.at))).toBe(true)
    expect(linePath(m.at, m.tops.map((r) => r[0]))).not.toMatch(/NaN|Infinity/)
    expect(linePath(m.at, m.tops.map((r) => r[0]))).toMatch(/^M[^L]*M/)
  })

  it('leave out a point whose x is an invalid Date or not a finite number', () => {
    const t = cartesian([{ name: 'a', points: [{ x: new Date(Date.UTC(2026, 10, 1)), y: 1 }, { x: new Date('nonsense'), y: 2 }, { x: new Date(Date.UTC(2026, 10, 2)), y: 3 }] }], { locale: 'en-US' })
    expect(t.rows.map((r) => [r.x, r.values[0]])).toEqual([['Nov 1', '1'], ['Nov 2', '3']])
    const n = cartesian([{ name: 'a', points: [{ x: 1, y: 1 }, { x: NaN, y: 2 }, { x: Infinity, y: 5 }, { x: 3, y: 3 }] }], { locale: 'en-US' })
    expect(n.keys).toEqual([1, 3])
    expect(n.at).toEqual([0, 100])
  })

  it('make a series of nothing else "No data"', () => {
    const m = cartesian([{ name: 'a', points: [{ x: 1, y: NaN }, { x: new Date('nonsense'), y: 2 }, { x: 2, y: Infinity }] }], { locale: 'en-US' })
    expect(m.empty).toBe(true)
    expect(m.rows).toEqual([])
  })
})
