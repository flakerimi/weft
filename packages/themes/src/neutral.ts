import type { Theme } from './tokens.ts'

export const neutral: Theme = {
  name: 'neutral',
  light: {
    bg: '#FAFAFA', surface: '#FFFFFF', 'surface-raised': '#FFFFFF', border: '#E4E4E7',
    text: '#18181B', 'text-muted': '#71717A', primary: '#2563EB', 'primary-soft': '#DBEAFE',
    danger: '#DC2626', warning: '#D97706', success: '#16A34A', info: '#0284C7', focus: '#2563EB',
  },
  dark: {
    bg: '#09090B', surface: '#18181B', 'surface-raised': '#27272A', border: '#27272A',
    text: '#FAFAFA', 'text-muted': '#A1A1AA', primary: '#3B82F6', 'primary-soft': '#172554',
    danger: '#EF4444', warning: '#F59E0B', success: '#22C55E', info: '#38BDF8', focus: '#60A5FA',
  },
  font: {
    sans: 'Inter, system-ui, sans-serif', mono: 'ui-monospace, monospace',
    weightBody: 400, weightHeading: 600, weightTitle: 700,
  },
  radius: { control: 8, card: 12, panel: 16 },
  control: { sm: 28, md: 36, lg: 44 },
  shadow: {
    control: '0 1px 2px color-mix(in srgb, CanvasText 25%, transparent)',
    card: 'none',
    popup: '0 8px 24px color-mix(in srgb, CanvasText 16%, transparent)',
    dialog: '0 8px 32px color-mix(in srgb, CanvasText 24%, transparent)',
  },
  border: { width: 1, strong: 2, focus: 2 },
  space: { 1: 4, 2: 8, 3: 12, 4: 16, 6: 24, 8: 32 },
  motion: { control: 150, layout: 220, dialog: 260, toast: 4000 },
  ease: { standard: [0.2, 0, 0, 1], emphasized: [0.3, 0, 0, 1] },
  // Series colours, checked in test/chart.test.ts: 3:1 on every ground, apart
  // from each other, and neighbours apart under red-green colour blindness.
  chart: {
    light: ['#2563EB', '#609D10', '#964101', '#E24484', '#90209B', '#1096C2'],
    dark: ['#3B82F6', '#FB5C99', '#967F0E', '#1BB0CE', '#6FB511', '#B74BC2'],
  },
}
