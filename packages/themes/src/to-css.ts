import { contrast, isHex, mix } from './contrast.ts'
import { colorKeys, tints, tones, type Theme } from './tokens.ts'

const spaceKeys = ['1', '2', '3', '4', '6', '8'] as const
const radiusKeys = ['control', 'card', 'panel'] as const
const motionKeys = ['control', 'layout', 'dialog', 'toast'] as const
const controlKeys = ['sm', 'md', 'lg'] as const
const shadowKeys = ['control', 'card', 'popup', 'dialog'] as const

/** Read a value by dotted path, or throw the one sentence a theme author needs. */
function need(theme: Theme, path: string): unknown {
  let value: unknown = theme
  for (const key of path.split('.')) {
    value = value != null && typeof value === 'object' ? (value as Record<string, unknown>)[key] : undefined
  }
  const empty = value === undefined || value === null || value === '' || (typeof value === 'number' && Number.isNaN(value))
  if (empty) throw new Error(`theme "${theme.name}" is missing ${path}`)
  return value
}

const curve = (theme: Theme, path: string) => {
  const c = need(theme, path)
  if (!Array.isArray(c) || c.length !== 4) throw new Error(`theme "${theme.name}" is missing ${path}`)
  return `cubic-bezier(${c.join(', ')})`
}

const block = (selector: string, lines: string[]) => `${selector} {\n${lines.join('\n')}\n}`
const colors = (theme: Theme, scheme: 'light' | 'dark') => [
  ...colorKeys.map((key) => `  --weft-color-${key}: ${need(theme, `${scheme}.${key}`)};`),
  ...toneColors(theme, scheme),
]

const AA = 4.5

/** A colour the contrast checks read, which must be #RRGGBB. */
function hexOf(theme: Theme, path: string): string {
  const value = String(need(theme, path))
  if (!isHex(value)) throw new Error(`theme "${theme.name}": ${path} is "${value}"; give it as #RRGGBB so its contrast can be checked.`)
  return value
}

/**
 * Each tone's `-fg` (text on its solid fill) and `-text` (the tone as text on
 * the page and its tints), chosen to reach AA. The fg is the better of the
 * theme's light text (dark.text) and dark text (light.text). The text is the
 * tone pulled toward the scheme's text, in 5% steps, just far enough to read
 * on bg, surface and surface-raised and on each tint over them.
 */
function toneColors(theme: Theme, scheme: 'light' | 'dark'): string[] {
  const lightInk = hexOf(theme, 'dark.text')
  const darkInk = hexOf(theme, 'light.text')
  const text = hexOf(theme, `${scheme}.text`)
  const grounds = (['bg', 'surface', 'surface-raised'] as const).map((g) => hexOf(theme, `${scheme}.${g}`))
  const lines: string[] = []
  for (const tone of tones) {
    const fill = hexOf(theme, `${scheme}.${tone}`)
    const fg = contrast(fill, lightInk) >= contrast(fill, darkInk) ? lightInk : darkInk
    if (contrast(fill, fg) < AA) {
      throw new Error(
        `theme "${theme.name}": neither its light text (${lightInk}) nor its dark text (${darkInk}) reaches 4.5:1 on ${scheme}.${tone} (${fill}); pick a ${tone} colour one of them can be read on.`,
      )
    }
    const behind = grounds.flatMap((g) => [0, ...Object.values(tints)].map((t) => mix(fill, g, t / 100)))
    let toned: string | undefined
    for (let share = 100; share >= 0 && !toned; share -= 5) {
      const candidate = mix(fill, text, share / 100)
      if (behind.every((b) => contrast(candidate, b) >= AA)) toned = candidate
    }
    if (!toned) throw new Error(`theme "${theme.name}": ${scheme}.text (${text}) does not reach 4.5:1 on its own grounds; darken or lighten it.`)
    lines.push(`  --weft-color-${tone}-fg: ${fg};`, `  --weft-color-${tone}-text: ${toned};`)
    lines.push(...pressed(theme, `${scheme}.${tone}`, tone, fill, fg))
  }
  // Neutral's solid fill is the text colour, with the page's background on it.
  lines.push(...pressed(theme, `${scheme}.text`, 'neutral', text, hexOf(theme, `${scheme}.bg`)))
  return lines
}

/**
 * `--weft-chart-1` to `-6`: a chart's series colours, each at 3:1 on the
 * scheme's bg, surface and surface-raised, so a line drawn in it can be seen
 * (WCAG 1.4.11).
 */
function chartColors(theme: Theme, scheme: 'light' | 'dark'): string[] {
  const grounds = (['bg', 'surface', 'surface-raised'] as const).map((g) => [g, hexOf(theme, `${scheme}.${g}`)] as const)
  const list = need(theme, `chart.${scheme}`) as string[]
  return [1, 2, 3, 4, 5, 6].map((n) => {
    const color = list[n - 1]
    if (!color) throw new Error(`theme "${theme.name}" is missing chart.${scheme}.${n}`)
    if (!isHex(color)) throw new Error(`theme "${theme.name}": chart.${scheme}.${n} is "${color}"; give it as #RRGGBB so its contrast can be checked.`)
    for (const [name, ground] of grounds) {
      if (contrast(color, ground) < 3) {
        throw new Error(
          `theme "${theme.name}": ${scheme} chart colour ${n} (${color}) is under 3:1 on ${scheme}.${name} (${ground}); pick a deeper colour so a line drawn in it can be seen.`,
        )
      }
    }
    return `  --weft-chart-${n}: ${color};`
  })
}

/** How much of the fill stays on hover and when active (pressed, or the current one of a set). */
const STATES = { hover: 0.85, active: 0.75 } as const

/**
 * A solid fill's hover and active colours, each still 4.5:1 with its text.
 * The fill is mixed toward its text where both states keep AA (lighter under
 * light text); otherwise both go toward the other ink (light.text when the
 * text is light, dark.text when it is dark), which only raises the contrast.
 */
function pressed(theme: Theme, path: string, tone: string, fill: string, fg: string): string[] {
  const lightInk = hexOf(theme, 'dark.text')
  const darkInk = hexOf(theme, 'light.text')
  const away = contrast(fg, lightInk) >= contrast(fg, darkInk) ? lightInk : darkInk
  // One direction for both states, so hover and active read as the same move.
  const toFg = Object.values(STATES).every((share) => contrast(mix(fill, fg, share), fg) >= AA)
  return Object.entries(STATES).map(([state, share]) => {
    const color = mix(fill, toFg ? fg : away, share)
    if (contrast(color, fg) < AA) {
      throw new Error(`theme "${theme.name}": no ${state} colour for ${path} (${fill}) keeps 4.5:1 with its text (${fg}); pick a ${tone} colour with more contrast.`)
    }
    return `  --weft-color-${tone}-${state}: ${color};`
  })
}

// Input changes the hit area and the smallest drawn thumb: a control's drawn
// height is --weft-control-sm/md/lg on pointer and touch alike, and an md
// control is max(--weft-control-md, --weft-hit-min) tall where it is used. A
// thumb or handle (a slider's) is drawn at least --weft-thumb-min: as its
// size says on pointer, 24 px on touch, where a finger covers it.
const pointerSizes = ['  --weft-hit-min: 24px;', '  --weft-thumb-min: 0px;']
const touchSizes = ['  --weft-hit-min: 44px;', '  --weft-thumb-min: 24px;']
const appDensity = ['  --weft-text-base: 0.875rem;', '  --weft-page-max: none;', '  --weft-section-gap: var(--weft-space-6);']
const landingDensity = ['  --weft-text-base: 1.125rem;', '  --weft-page-max: 1200px;', '  --weft-section-gap: var(--weft-space-8);']

/**
 * Render a theme as CSS custom properties: scheme blocks, then density blocks.
 * Without a WeftProvider the input comes from `(pointer: coarse)`; a provider's
 * `data-weft-input` overrides it for its subtree. Throws for any missing token.
 */
export function themeToCss(theme: Theme): string {
  const shared = [
    '  color-scheme: light;',
    ...colors(theme, 'light'),
    ...spaceKeys.map((k) => `  --weft-space-${k}: ${need(theme, `space.${k}`)}px;`),
    ...radiusKeys.map((k) => `  --weft-radius-${k}: ${need(theme, `radius.${k}`)}px;`),
    ...controlKeys.map((k) => `  --weft-control-${k}: ${need(theme, `control.${k}`)}px;`),
    ...shadowKeys.map((k) => `  --weft-shadow-${k}: ${need(theme, `shadow.${k}`)};`),
    `  --weft-border-width: ${need(theme, 'border.width')}px;`,
    `  --weft-border-width-strong: ${need(theme, 'border.strong')}px;`,
    `  --weft-focus-width: ${need(theme, 'border.focus')}px;`,
    ...motionKeys.map((k) => `  --weft-duration-${k}: ${need(theme, `motion.${k}`)}ms;`),
    `  --weft-ease-standard: ${curve(theme, 'ease.standard')};`,
    `  --weft-ease-emphasized: ${curve(theme, 'ease.emphasized')};`,
    `  --weft-font-sans: ${need(theme, 'font.sans')};`,
    `  --weft-font-mono: ${need(theme, 'font.mono')};`,
    `  --weft-weight-body: ${need(theme, 'font.weightBody')};`,
    `  --weft-weight-heading: ${need(theme, 'font.weightHeading')};`,
    `  --weft-weight-title: ${need(theme, 'font.weightTitle')};`,
    ...pointerSizes,
    ...appDensity,
  ]
  const dark = ['  color-scheme: dark;', ...colors(theme, 'dark')]
  return [
    `/* Weft theme: ${theme.name}. Generated by @weft/themes; do not edit. */`,
    // The scheme blocks add no specificity, so a site's own `:root, [data-weft-scheme] { --weft-… }`
    // after the theme wins in light and in dark alike, on the page and inside an element (or an
    // overlay) with a scheme of its own; between themselves the later block wins, as before.
    block(':where(:root, [data-weft-scheme="light"])', shared),
    block(':where([data-weft-scheme="dark"])', dark),
    `@media (prefers-color-scheme: dark) {\n${block(':where(:root:not([data-weft-scheme="light"]))', dark)}\n}`,
    `@media (pointer: coarse) {\n${block(':root:not([data-weft-input])', touchSizes)}\n}`,
    block('[data-weft-input="pointer"]', pointerSizes),
    block('[data-weft-input="touch"]', touchSizes),
    block('[data-weft-surface="landing"]', landingDensity),
    block('[data-weft-surface="app"]', appDensity),
    '',
  ].join('\n\n')
}

/**
 * A theme's chart colours, `--weft-chart-1` to `-6`, as a stylesheet of their
 * own (`<name>-chart.css`): the theme's scheme blocks, under its selectors,
 * holding nothing else. The theme is inlined on every page; this comes with
 * chart.css, which imports it, so a page has the colours when it draws a
 * chart. Throws for a missing colour, or one under 3:1 on its grounds.
 */
export function chartToCss(theme: Theme): string {
  const block = (selector: string, lines: string[]) => `${selector} {\n${lines.join('\n')}\n}`
  const dark = chartColors(theme, 'dark')
  return [
    `/* Weft theme: ${theme.name}, its chart colours. Generated by @weft/themes; do not edit. */`,
    block(':where(:root, [data-weft-scheme="light"])', chartColors(theme, 'light')),
    block(':where([data-weft-scheme="dark"])', dark),
    `@media (prefers-color-scheme: dark) {\n${block(':where(:root:not([data-weft-scheme="light"]))', dark)}\n}`,
    '',
  ].join('\n\n')
}
