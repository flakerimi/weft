import { afterEach, describe, expect, it, vi } from 'vitest'
import ContextCases from '../fixtures/overlays/ContextCases.vue'
import { mount } from '../mount.ts'
import { $, $$, active, key, press, reset, settle } from './helpers.ts'

let unmount: (() => void) | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  vi.useRealTimers()
  reset()
})
async function cases(props: Record<string, unknown> = {}) {
  const m = mount(ContextCases, props)
  unmount = m.unmount
  await settle()
  return m
}
const menu = () => $('[role="menu"]')
const contextmenu = (el: Element, x = 120, y = 80) => {
  const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: x, clientY: y })
  el.dispatchEvent(event)
  return event
}
const touch = (el: Element, type: string, x = 50, y = 50) =>
  el.dispatchEvent(new PointerEvent(type, { bubbles: true, cancelable: true, pointerType: 'touch', pointerId: 3, clientX: x, clientY: y }))

describe('ContextMenu', () => {
  it('opens its menu at the pointer on a right press, in place of the browser’s, first item focused', async () => {
    // A viewport with room, which happy-dom (no layout) does not report.
    const html = document.documentElement
    Object.defineProperty(html, 'clientWidth', { value: 1024, configurable: true })
    Object.defineProperty(html, 'clientHeight', { value: 768, configurable: true })
    await cases()
    const event = contextmenu($('.area'))
    await settle()
    expect(event.defaultPrevented).toBe(true)
    expect(menu()).not.toBeNull()
    expect(menu().getAttribute('aria-label')).toBe('Clipboard')
    expect(active()!.textContent!.trim()).toBe('Copy')
    expect(menu().style.left).toBe('120px')
    expect(menu().style.top).toBe('86px') // 6 px under the pointer
    Reflect.deleteProperty(html, 'clientWidth')
    Reflect.deleteProperty(html, 'clientHeight')
  })

  it('works the menu by keyboard and closes back to where focus was', async () => {
    const m = await cases()
    $('.area').focus()
    contextmenu($('.area'), 0, 0) // the context menu key: no pointer position
    await settle()
    key('ArrowDown')
    key('Enter')
    await settle()
    expect(m.exposed.log).toEqual(['paste'])
    expect(menu()).toBeNull()
    expect(active()).toBe($('.area'))
  })

  it('opens from the keyboard by Shift+F10 and by the menu key, where a browser sends no contextmenu for them', async () => {
    // Chrome on macOS sends none: the keys open the menu themselves.
    for (const init of [{ key: 'F10', shiftKey: true }, { key: 'ContextMenu' }]) {
      const m = await cases()
      $('.area').focus()
      const event = new KeyboardEvent('keydown', { ...init, bubbles: true, cancelable: true })
      $('.area').dispatchEvent(event)
      await settle()
      expect(event.defaultPrevented, init.key).toBe(true)
      expect(menu(), init.key).not.toBeNull()
      expect(active()!.textContent!.trim()).toBe('Copy')
      key('Escape')
      await settle()
      expect(menu()).toBeNull()
      expect(active()).toBe($('.area'))
      m.unmount()
      unmount = undefined
    }
    // F10 alone is not the command, and a disabled one opens nothing.
    await cases()
    $('.area').dispatchEvent(new KeyboardEvent('keydown', { key: 'F10', bubbles: true, cancelable: true }))
    await settle()
    expect(menu()).toBeNull()
    unmount!()
    await cases({ disabled: true })
    const off = new KeyboardEvent('keydown', { key: 'ContextMenu', bubbles: true, cancelable: true })
    $('.area').dispatchEvent(off)
    await settle()
    expect(off.defaultPrevented).toBe(false)
    expect(menu()).toBeNull()
  })

  it('closes on Escape and on a press outside', async () => {
    await cases()
    contextmenu($('.area'))
    await settle()
    key('Escape')
    await settle()
    expect(menu()).toBeNull()
    contextmenu($('.area'))
    await settle()
    press($('.after'))
    await settle()
    expect(menu()).toBeNull()
  })

  it('leaves the browser’s menu alone when disabled', async () => {
    await cases({ disabled: true })
    const event = contextmenu($('.area'))
    await settle()
    expect(event.defaultPrevented).toBe(false)
    expect(menu()).toBeNull()
  })

  describe('on touch', () => {
    it('opens on a long press as a bottom sheet, and the click that ends the press does not close it', async () => {
      vi.useFakeTimers()
      const m = mount(ContextCases, { input: 'touch' })
      unmount = m.unmount
      await vi.runAllTimersAsync()
      touch($('.area'), 'pointerdown')
      await vi.advanceTimersByTimeAsync(400)
      expect(menu()).toBeNull()
      await vi.advanceTimersByTimeAsync(300)
      expect(menu()).not.toBeNull()
      expect(menu().dataset.form).toBe('sheet')
      touch($('.area'), 'pointerup')
      $('.weft-overlay-backdrop').dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
      await vi.advanceTimersByTimeAsync(0)
      expect(menu()).not.toBeNull()
      expect($$('[role="menuitem"]', menu())).toHaveLength(2)
    })

    it('keeps focus in the menu when the finger lifts: the mousedown a browser sends after a touch does not take it', async () => {
      // After a touch ends the browser sends mousedown, mouseup and click
      // where the finger was. The mousedown would move focus to what is
      // there (the backdrop: nothing, so the body), out of the menu.
      vi.useFakeTimers()
      const m = mount(ContextCases, { input: 'touch' })
      unmount = m.unmount
      await vi.runAllTimersAsync()
      touch($('.area'), 'pointerdown')
      await vi.advanceTimersByTimeAsync(700)
      expect(menu()).not.toBeNull()
      const focused = active()
      expect(menu().contains(focused)).toBe(true)
      touch($('.area'), 'pointerup')
      const down = new MouseEvent('mousedown', { bubbles: true, cancelable: true })
      $('.weft-overlay-backdrop').dispatchEvent(down)
      expect(down.defaultPrevented, 'the mousedown after the long press').toBe(true)
      expect(active()).toBe(focused)
      // Only that one: a press later is the user's own.
      await vi.advanceTimersByTimeAsync(700)
      const later = new MouseEvent('mousedown', { bubbles: true, cancelable: true })
      menu().dispatchEvent(later)
      expect(later.defaultPrevented, 'a later mousedown').toBe(false)
    })

    it('does not open when the finger moves (a scroll) or lifts early', async () => {
      vi.useFakeTimers()
      const m = mount(ContextCases, { input: 'touch' })
      unmount = m.unmount
      await vi.runAllTimersAsync()
      touch($('.area'), 'pointerdown')
      touch($('.area'), 'pointermove', 50, 80)
      await vi.advanceTimersByTimeAsync(1000)
      expect(menu()).toBeNull()
      touch($('.area'), 'pointerdown')
      await vi.advanceTimersByTimeAsync(200)
      touch($('.area'), 'pointerup')
      await vi.advanceTimersByTimeAsync(1000)
      expect(menu()).toBeNull()
    })
  })
})
