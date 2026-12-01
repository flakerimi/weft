// The chart colours, --weft-chart-1 to --weft-chart-6: six per scheme in every
// theme, each a line that can be seen on the page (3:1 on bg, surface and
// surface-raised, WCAG 1.4.11, which the build checks), in an order where
// neighbours stay apart for people with full colour vision and for those with
// red-green colour blindness. Neighbours are what a stack or a legend puts side
// by side; the checks are the data-viz method's: OKLab distance ×100 of at
// least 15 between any two colours of a scheme, and at least 8 between
// neighbours under a simulated protanopia and deuteranopia (Machado, Oliveira
// and Fernandes 2009, severity 1).
import { describe, expect, it } from 'vitest'
import { contrast } from '../src/contrast.ts'
import { editor } from '../src/editor.ts'
import { lisa, type LisaTokens } from '../src/lisa.ts'
import { neutral } from '../src/neutral.ts'
import { sandstorm } from '../src/sandstorm.ts'
import { synthwave } from '../src/synthwave.ts'
import { chartToCss, themeToCss } from '../src/to-css.ts'
import type { Theme } from '../src/tokens.ts'
import { weft } from '../src/weft.ts'
import tokens from '../src/lisa/tokens.json' with { type: 'json' }

type V = [number, number, number]
const lin = (hex: string): V =>
  [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)) as V
const times = (m: number[][], v: V): V => m.map((r) => r[0]! * v[0] + r[1]! * v[1] + r[2]! * v[2]) as V
const oklab = (v: V): V => {
  const [l, m, s] = times([[0.4122214708, 0.5363325363, 0.0514459929], [0.2119034982, 0.6806995451, 0.1073969566], [0.0883024619, 0.2817188376, 0.6299787005]], v).map(Math.cbrt) as V
  return times([[0.2104542553, 0.793617785, -0.0040720468], [1.9779984951, -2.428592205, 0.4505937099], [0.0259040371, 0.7827717662, -0.808675766]], [l, m, s])
}
const clamp = (v: V): V => v.map((c) => Math.min(1, Math.max(0, c))) as V
const SIM = {
  protan: [[0.152286, 1.052583, -0.204868], [0.114503, 0.786281, 0.099216], [-0.003882, -0.048116, 1.051998]],
  deutan: [[0.367322, 0.860646, -0.227968], [0.280085, 0.672501, 0.047413], [-0.01182, 0.04294, 0.968881]],
}
const distance = (a: string, b: string, sim?: keyof typeof SIM) => {
  const see = (hex: string) => oklab(sim ? clamp(times(SIM[sim], lin(hex))) : lin(hex))
  const [x, y] = [see(a), see(b)]
  return Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2]) * 100
}

const themes: Theme[] = [neutral, lisa(tokens as unknown as LisaTokens), weft, synthwave, editor, sandstorm]

describe.each(themes.map((t) => [t.name, t] as const))('%s', (_, theme) => {
  for (const scheme of ['light', 'dark'] as const) {
    const colours = theme.chart[scheme]

    it(`${scheme}: has six chart colours, each #RRGGBB`, () => {
      expect(colours).toHaveLength(6)
      for (const c of colours) expect(c).toMatch(/^#[0-9A-F]{6}$/)
    })

    it(`${scheme}: each colour reaches 3:1 on the page, cards and raised panels`, () => {
      for (const c of colours) {
        for (const ground of [theme[scheme].bg, theme[scheme].surface, theme[scheme]['surface-raised']]) {
          expect(contrast(c, ground), `${c} on ${ground}`).toBeGreaterThanOrEqual(3)
        }
      }
    })

    it(`${scheme}: any two colours differ, and neighbours stay apart under red-green colour blindness`, () => {
      colours.forEach((a, i) => {
        for (const b of colours.slice(i + 1)) expect(distance(a, b), `${a} and ${b}`).toBeGreaterThanOrEqual(15)
        const b = colours[i + 1]
        if (b) for (const sim of ['protan', 'deutan'] as const) expect(distance(a, b, sim), `${a} and ${b}, ${sim}`).toBeGreaterThanOrEqual(8)
      })
    })
  }
})

// Not in the theme, which every page inlines: a stylesheet of their own,
// <name>-chart.css, that chart.css imports, so a page has them exactly when it
// draws a chart. Under the theme's own selectors, in each scheme's block, so an
// override on [data-weft-scheme="dark"] changes the dark one alone.
it.each(themes.map((t) => [t.name, t] as const))('%s keeps its chart colours out of the theme, in a stylesheet of their own', (_, theme) => {
  expect(themeToCss(theme)).not.toContain('--weft-chart-')
  const css = chartToCss(theme)
  const light = /:where\(:root, \[data-weft-scheme="light"\]\) \{[^}]*\}/.exec(css)![0]
  const dark = /:where\(\[data-weft-scheme="dark"\]\) \{[^}]*\}/.exec(css)![0]
  const media = /@media \(prefers-color-scheme: dark\) \{\s*:where\(:root:not\(\[data-weft-scheme="light"\]\)\) \{[^}]*\}/.exec(css)![0]
  theme.chart.light.forEach((c, i) => expect(light).toContain(`--weft-chart-${i + 1}: ${c};`))
  theme.chart.dark.forEach((c, i) => {
    expect(dark).toContain(`--weft-chart-${i + 1}: ${c};`)
    expect(media).toContain(`--weft-chart-${i + 1}: ${c};`)
  })
  // Nothing but the chart colours.
  expect(css.replace(/\/\*[\s\S]*?\*\//g, '').match(/--[a-z0-9-]+:/g)!.every((d) => d.startsWith('--weft-chart-'))).toBe(true)
})

it('refuses a chart colour that cannot be seen on the page, in one sentence', () => {
  const pale = structuredClone(neutral)
  pale.chart.light[2] = '#F4F4F5'
  expect(() => chartToCss(pale)).toThrow(
    'theme "neutral": light chart colour 3 (#F4F4F5) is under 3:1 on light.bg (#FAFAFA); pick a deeper colour so a line drawn in it can be seen.',
  )
})

it('refuses a theme with fewer than six chart colours', () => {
  const short = structuredClone(neutral)
  short.chart.dark = short.chart.dark.slice(0, 5) as Theme['chart']['dark']
  expect(() => chartToCss(short)).toThrow('theme "neutral" is missing chart.dark.6')
})
