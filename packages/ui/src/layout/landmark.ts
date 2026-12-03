// A document has one <main>. An AppShell draws it round the page, and a Page
// draws one too when nothing above it has: through this, a Page inside an
// AppShell knows, and draws a <div> in its place, keeping its <h1>.
import { inject, provide, type InjectionKey } from 'vue'

const MAIN: InjectionKey<boolean> = Symbol('weft-main')

/**
 * Says whether what is inside the caller is inside the page's <main>: true
 * from the component that draws it; false from an Island on the server,
 * whose component the browser hydrates as an app of its own, with nothing
 * above it, so both draw the same.
 */
export function provideMain(drawn: boolean): void {
  provide(MAIN, drawn)
}

/** Whether a component above already draws the page's <main>; read once, at setup. */
export function useInsideMain(): boolean {
  return inject(MAIN, false)
}
