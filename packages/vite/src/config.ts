import vue from '@vitejs/plugin-vue'
import { createRequire } from 'node:module'
import { join } from 'node:path'
import { loadConfigFromFile, mergeConfig, type ConfigEnv, type InlineConfig, type Plugin, type PluginOption } from 'vite'
import { weftAutoImport } from './auto-import.ts'
import { weftContent } from './content.ts'
import { weftFiles } from './files.ts'
import { weftIcons } from './icons.ts'

async function flatten(option: PluginOption, out: Plugin[] = []): Promise<Plugin[]> {
  const value = await option
  if (Array.isArray(value)) for (const o of value) await flatten(o, out)
  else if (value && 'name' in value) out.push(value as Plugin)
  return out
}

/** The chart colours' stylesheet: what `@weft/themes/chart.css` means while building with a theme. */
export const CHART_COLOURS = '@weft/themes/chart.css'

/**
 * `@weft/themes/chart.css`, which @weft/ui's chart.css imports, as the chart
 * colours of the site's theme (`@weft/themes/<theme>-chart.css`, from the
 * @weft/themes that @weft/ui uses, as the theme itself is read). Vite applies
 * an alias to a stylesheet's `@import` and to a script's import alike, so a
 * page has its theme's chart colours when its module graph holds a chart, in
 * the page build and the dev server the same. A site without @weft/ui has no
 * charts, and gets no alias.
 */
export function chartColours(root: string, theme: string): Plugin {
  let file: string | undefined
  try {
    const base = createRequire(join(root, 'package.json')).resolve('@weft/ui/styles/base.css')
    file = createRequire(base).resolve(`@weft/themes/${theme}-chart.css`)
  } catch {
    // No @weft/ui, or a @weft/themes without chart colours: nothing to point at.
  }
  return {
    name: 'weft:chart-colours',
    config: () => (file ? { resolve: { alias: [{ find: /^@weft\/themes\/chart\.css$/, replacement: file }] } } : undefined),
  }
}

/**
 * The Vite config for work on the site at `root`: the site's own `vite.config`
 * if it has one, with `ours` merged over it. `vue()` is added unless the site's
 * config already has it, since two would compile every SFC twice;
 * `weftIcons()` unless it already has that, so pages and islands draw their
 * icons; `weftContent()` likewise, so pages read the site's Markdown;
 * `weftFiles()`, so pages write files beside them; and `weftAutoImport()`,
 * so pages and islands use Weft's components without importing them (it runs
 * before `vite:vue` wherever it is listed, being `enforce: 'pre'`); and
 * `chartColours()`, so a chart draws in the colours of `theme` (default
 * `neutral`, the page build's default).
 */
export async function siteConfig(root: string, env: ConfigEnv, ours: InlineConfig, theme = 'neutral'): Promise<InlineConfig> {
  const loaded = await loadConfigFromFile(env, undefined, root, 'error')
  const site = loaded?.config ?? {}
  const names = new Set((await flatten(site.plugins)).map((p) => p.name))
  const added = [
    ...(names.has('vite:vue') ? [] : [vue()]),
    ...(names.has('weft:icons') ? [] : weftIcons()),
    ...(names.has('weft:content') ? [] : [weftContent()]),
    ...(names.has('weft:files') ? [] : [weftFiles()]),
    ...(names.has('weft:auto-import') ? [] : [weftAutoImport()]),
    chartColours(root, theme),
  ]
  const merged = mergeConfig(site, { ...ours, plugins: [...added, ...(ours.plugins ?? [])] })
  return { ...merged, root, configFile: false, mode: env.mode }
}
