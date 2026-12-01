export const colorKeys = [
  'bg', 'surface', 'surface-raised', 'border', 'text', 'text-muted',
  'primary', 'primary-soft', 'danger', 'warning', 'success', 'info', 'focus',
] as const

/**
 * The tones a component can be drawn in, besides neutral (the text colour).
 * For each, `themeToCss` works out at build two colours a theme does not
 * give: `--weft-color-<tone>-fg`, the text on a solid fill (the better of the
 * theme's two inks, light.text and dark.text), and `--weft-color-<tone>-text`,
 * the tone as text on the page and on its tints. Both reach WCAG AA (4.5:1),
 * or the build refuses.
 */
export const tones = ['primary', 'danger', 'warning', 'success'] as const
export type Tone = (typeof tones)[number]

/**
 * The tints, in percent of the tone over the ground behind, that tinted
 * variants draw under their text: a soft fill, the soft fill on hover, and
 * the hover of outline and ghost. @weft/ui's CSS uses exactly these.
 */
export const tints = { soft: 14, softHover: 22, quiet: 10 } as const

export type ColorKey = (typeof colorKeys)[number]
export type ColorSet = Record<ColorKey, string>
export type Curve = [number, number, number, number]
/** Six #RRGGBB colours, a chart's series in order. */
export type ChartColors = [string, string, string, string, string, string]

export interface Theme {
  name: string
  light: ColorSet
  dark: ColorSet
  font: { sans: string; mono: string; weightBody: number; weightHeading: number; weightTitle: number }
  /** px */
  radius: { control: number; card: number; panel: number }
  /**
   * px: the drawn height of a control at each size, for pointer and touch
   * alike, as `--weft-control-sm/md/lg`; these are the only control heights a
   * theme sets. On touch a control's hit area is at least `--weft-hit-min`:
   * an md Button or Input grows to it (`max(md, hit-min)`); a small or square
   * control keeps its size and extends its hit area with a pseudo-element.
   */
  control: { sm: number; md: number; lg: number }
  /**
   * CSS `box-shadow` values, as `--weft-shadow-*`: `control`, the small raised
   * parts of controls (a switch's or a slider's thumb, a selected pill tab);
   * `card`, resting surfaces (Card, StatCard, a Table's box and its cards);
   * `popup`, what floats over the page (menus, popovers, select lists,
   * toasts; a tooltip draws none); `dialog`, dialogs, sheets and the command palette.
   * `none` draws none.
   */
  shadow: { control: string; card: string; popup: string; dialog: string }
  /**
   * px: `width`, every hairline (control, card and table borders, dividers),
   * as `--weft-border-width`; `strong`, emphasised lines (a tab's indicator,
   * a slider thumb's ring, a key cap's bottom edge), as
   * `--weft-border-width-strong`; `focus`, the focus ring's outline, as
   * `--weft-focus-width`. 0 draws no line.
   */
  border: { width: number; strong: number; focus: number }
  /** px */
  space: { 1: number; 2: number; 3: number; 4: number; 6: number; 8: number }
  /** ms: transitions, and `toast`, how long a toast stays before it leaves on its own (an interaction delay, kept under reduced motion). */
  motion: { control: number; layout: number; dialog: number; toast: number }
  ease: { standard: Curve; emphasized: Curve }
  /**
   * The series colours of a chart, in order, as `--weft-chart-1` to `-6`, for
   * each scheme. Each reaches 3:1 on bg, surface and surface-raised (WCAG
   * 1.4.11), or the build refuses. They are ordered so that neighbours stay
   * apart under red-green colour blindness: test/chart.test.ts holds the
   * checks, and a theme's colours were picked to pass them.
   */
  chart: { light: ChartColors; dark: ChartColors }
}
