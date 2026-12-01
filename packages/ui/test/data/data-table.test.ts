import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import DataTableCases, { type Product, type ProductInput } from '../fixtures/data/DataTableCases.vue'
import { registerIcon } from '../../src/basics/icons.ts'
import type { EntitySchema } from '../../src/data/entity.ts'
import type { TableQuery, TableResult } from '../../src/data/table.ts'
import { mount } from '../mount.ts'
import { installResizeObserver } from '../resize-observer.ts'
import { $, $$, overlays, reset, settle } from '../overlays/helpers.ts'
// What perm loads on demand, taken as fetched, as it is once one on the page has asked.
import '../../src/session/load.ts'

beforeAll(() => {
  for (const name of ['plus', 'pencil', 'trash']) registerIcon(name, '<path d="M0 0"/>')
})

let unmount: (() => void) | undefined
let ro: ReturnType<typeof installResizeObserver> | undefined
afterEach(() => {
  unmount?.()
  unmount = undefined
  ro?.restore()
  ro = undefined
  reset()
})

const fn = <F,>(f: F) => () => f

const SCHEMA: EntitySchema = {
  name: { type: 'string', required: true },
  price: { type: 'number', required: true, min: 0 },
  sale: { type: 'number', min: 0, nullable: true },
  status: { type: 'string', required: true, enum: ['draft', 'live'] },
}

const PRODUCTS: Product[] = [
  { id: 1, name: 'Brass Lamp', price: 48, sale: 36, status: 'live' },
  { id: 2, name: 'Cast Kettle', price: 32, sale: null, status: 'draft' },
]

function makeResource(initial: Product[] = PRODUCTS) {
  let rows = initial.map((r) => ({ ...r }))
  let nextId = rows.length + 1
  const listCalls: TableQuery[] = []
  const list = vi.fn(async (q: TableQuery): Promise<TableResult<Product>> => {
    listCalls.push(q)
    let out = [...rows]
    if (q.q) {
      const term = q.q.toLowerCase()
      out = out.filter((r) => r.name.toLowerCase().includes(term))
    }
    if (q.filter?.status) {
      out = out.filter((r) => r.status === q.filter!.status)
    }
    return { items: out, total: out.length }
  })
  const create = vi.fn(async (body: ProductInput): Promise<Product> => {
    const item: Product = { id: nextId++, ...body }
    rows.push(item)
    return item
  })
  const update = vi.fn(async (id: number, body: Partial<ProductInput>): Promise<Product> => {
    const idx = rows.findIndex((r) => r.id === id)
    rows[idx] = { ...rows[idx]!, ...body }
    return rows[idx]!
  })
  const remove = vi.fn(async (id: number): Promise<void> => {
    rows = rows.filter((r) => r.id !== id)
  })
  return { resource: { list, create, update, remove }, listCalls, list, create, update, remove }
}

async function cases(props: Record<string, unknown> = {}) {
  const m = mount(DataTableCases, { schema: SCHEMA, ...props })
  unmount = m.unmount
  await settle()
  return m
}

describe('DataTable', () => {
  it('wires resource.list to Table, renders debounced search and filterDefs (with labels.anyFilter and allLabel), and forwards cell slots', async () => {
    const { resource, listCalls } = makeResource()
    await cases({
      resource,
      searchDebounce: 0,
      filterDefs: [
        { key: 'status', label: 'Status', items: ['draft', 'live'], allLabel: 'All statuses' },
        { key: 'mode', label: 'Mode', items: ['auto', 'manual'], allLabel: false },
      ],
      customStatusCell: true,
    })
    expect(listCalls).toHaveLength(1)
    expect($$('.custom-status').map((el) => el.textContent)).toEqual(['LIVE', 'DRAFT'])

    // Filter radio options include 'All statuses' ('') + Draft + Live, while allLabel: false adds none
    const filterRadios = $$('.weft-radio__label').map((el) => el.textContent!.trim())
    expect(filterRadios).toEqual(['All statuses', 'Draft', 'Live', 'Auto', 'Manual'])

    // Choosing 'live' filters the table
    const liveInput = $$<HTMLInputElement>('.weft-radio__input')[2]!
    liveInput.click()
    liveInput.dispatchEvent(new Event('change', { bubbles: true }))
    await settle()
    expect(listCalls.at(-1)?.filter).toEqual({ status: 'live' })
    expect($$('.custom-status').map((el) => el.textContent)).toEqual(['LIVE'])

    // Typing in search queries with q
    const searchInput = $<HTMLInputElement>('input[type="search"]')
    searchInput.value = 'Brass'
    searchInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()
    expect(listCalls.at(-1)?.q).toBe('Brass')
  })

  it('switches toolbar filter from RadioGroup to a labelled Select combobox when narrow', async () => {
    ro = installResizeObserver()
    const { resource } = makeResource()
    const m = await cases({
      resource,
      filterDefs: [{ key: 'status', label: 'Status', items: ['draft', 'live'] }],
    })
    const dtRoot = m.el.querySelector<HTMLElement>('.weft-data-table')!
    ro.report(dtRoot, 375)
    await settle()
    expect(dtRoot.querySelector('[role="radiogroup"]')).toBeNull()
    const combo = dtRoot.querySelector<HTMLElement>('[role="combobox"]')!
    expect(combo).not.toBeNull()
    const statusLabel = [...dtRoot.querySelectorAll('label')].find((l) => l.textContent!.trim() === 'Status')!
    expect(statusLabel.getAttribute('for')).toBe(combo.id)
    // The empty filter is the Any choice, which the Select shows, not a blank.
    expect(combo.textContent!.trim()).toBe('Any')
  })

  it('shows the all choice in a Select filter, labels.anyFilter or allLabel, at any width', async () => {
    const { resource } = makeResource()
    const m = await cases({
      resource,
      filterDefs: [
        { key: 'kind', label: 'Kind', items: ['a', 'b', 'c', 'd', 'e'] },
        { key: 'size', label: 'Size', items: ['s', 'm'], control: 'select', allLabel: 'Every size' },
      ],
      labels: { anyFilter: 'Alle' },
    })
    const combos = [...m.el.querySelectorAll<HTMLElement>('.weft-data-table [role="combobox"]')]
    expect(combos.map((c) => c.textContent!.trim())).toEqual(['Alle', 'Every size'])
  })

  it('gives row Edit and Delete buttons aria-labels with the item name, and uses md size on touch input', async () => {
    const { resource } = makeResource()
    await cases({ resource, input: 'touch' })
    const editBtns = $$<HTMLButtonElement>('button[data-weft-row-action="edit"]')
    const delBtns = $$<HTMLButtonElement>('button[data-weft-row-action="delete"]')
    expect(editBtns.map((b) => b.getAttribute('aria-label'))).toEqual(['Edit Brass Lamp', 'Edit Cast Kettle'])
    expect(delBtns.map((b) => b.getAttribute('aria-label'))).toEqual(['Delete Brass Lamp', 'Delete Cast Kettle'])
    expect(editBtns[0]!.dataset.size).toBe('md')
    expect(delBtns[0]!.dataset.size).toBe('md')
  })

  it('opens EntityDialog in create mode from the New button, calls create, and refreshes the table', async () => {
    const { resource, create, listCalls } = makeResource()
    const m = await cases({
      resource,
      defaults: { price: 15, status: 'draft' },
    })
    const newBtn = $$('button').find((b) => b.textContent!.trim() === 'New product')!
    newBtn.click()
    await settle()

    const dialog = $('[role="dialog"]', overlays()!)
    expect(dialog.textContent).toContain('New product')
    const nameInput = $<HTMLInputElement>('input[name="name"]', dialog)
    nameInput.value = 'Linen Towel'
    nameInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()

    const submit = $$('button', dialog).find((b) => b.textContent!.trim() === 'Create')!
    submit.click()
    await settle()

    expect(create).toHaveBeenCalledWith({ name: 'Linen Towel', price: 15, sale: null, status: 'draft' })
    expect(m.exposed.savedRecords).toHaveLength(1)
    expect(listCalls.length).toBeGreaterThanOrEqual(2)
    expect($('tbody').textContent).toContain('Linen Towel')
  })

  it('opens EntityDialog in edit mode from a row Edit button, sends only changed fields, and refreshes', async () => {
    const { resource, update } = makeResource()
    await cases({ resource })
    const editBtn = $$('tbody button').find((b) => b.textContent!.trim() === 'Edit')!
    editBtn.click()
    await settle()

    const dialog = $('[role="dialog"]', overlays()!)
    expect(dialog.textContent).toContain('Edit Brass Lamp')
    const nameInput = $<HTMLInputElement>('input[name="name"]', dialog)
    nameInput.value = 'Polished Brass Lamp'
    nameInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settle()

    const saveBtn = $$('button', dialog).find((b) => b.textContent!.trim() === 'Save')!
    saveBtn.click()
    await settle()

    expect(update).toHaveBeenCalledWith(1, { name: 'Polished Brass Lamp' })
    expect($('tbody').textContent).toContain('Polished Brass Lamp')
  })

  it('passes a #<key>-field slot to EntityDialog, which draws every other field itself', async () => {
    const schema: EntitySchema = { ...SCHEMA, tag_ids: { kind: 'list' } }
    const fields = [{ name: 'name' }, { name: 'price' }, { name: 'tag_ids', label: 'Tags' }]
    const { resource, create, update } = makeResource([{ ...PRODUCTS[0]!, tag_ids: [3] }])
    const m = await cases({ resource, schema, fields, customTagsField: true, defaults: { status: 'draft' } })

    $$('button').find((b) => b.textContent!.trim() === 'New product')!.click()
    await settle()
    let dialog = $('[role="dialog"]', overlays()!)
    // The slot's control sits in EntityDialog's own FormField, labelled from fields.
    const tags = $<HTMLButtonElement>('.custom-tags', dialog)
    expect(tags.dataset.kind).toBe('list')
    expect(tags.dataset.name).toBe('tag_ids')
    expect(tags.closest('.weft-form-field')?.textContent).toContain('Tags')
    // The other fields are EntityDialog's.
    const nameInput = $<HTMLInputElement>('input[name="name"]', dialog)
    nameInput.value = 'Linen Towel'
    nameInput.dispatchEvent(new Event('input', { bubbles: true }))
    tags.click()
    await settle()
    expect(tags.textContent).toContain('Tags: 7')
    $$('button', dialog).find((b) => b.textContent!.trim() === 'Create')!.click()
    await settle()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ name: 'Linen Towel', tag_ids: [7] }))

    $$('tbody button').find((b) => b.getAttribute('aria-label') === 'Edit Brass Lamp')!.click()
    await settle()
    dialog = $('[role="dialog"]', overlays()!)
    expect($('.custom-tags', dialog).textContent).toContain('Tags: 3')
    const seen = m.exposed.tagsFieldRecords as (Product | null)[]
    expect(seen.at(0)).toBeNull()
    expect(seen.at(-1)).toMatchObject({ id: 1, name: 'Brass Lamp' })
    $<HTMLButtonElement>('.custom-tags', dialog).click()
    await settle()
    $$('button', dialog).find((b) => b.textContent!.trim() === 'Save')!.click()
    await settle()
    expect(update).toHaveBeenCalledWith(1, { tag_ids: [3, 7] })
  })

  it('opens ConfirmDialog from a row Delete button, shows an Alert (role="alert") when remove fails, and restores focus to the next row Delete button (or New button) when it succeeds', async () => {
    const { resource } = makeResource()
    let shouldFail = true
    const remove = vi.fn(async (id: number) => {
      if (shouldFail) throw { status: 409, code: 'conflict', message: 'Product is in an open order.', fields: {} }
      return resource.remove(id)
    })
    const m = await cases({
      resource: { ...resource, remove },
    })
    const delBtn = $$('tbody button').find((b) => b.textContent!.trim() === 'Delete')!
    delBtn.focus()
    delBtn.click()
    await settle()

    const alertDialog = () => $('[role="alertdialog"]', overlays()!)
    expect(alertDialog().textContent).toContain('Delete Brass Lamp?')

    const confirmBtn = () => $$('button', alertDialog()).find((b) => b.textContent!.trim() === 'Delete')!
    confirmBtn().click()
    await settle()

    // Failed: dialog stays open and shows the error sentence with role="alert" inside ConfirmDialog
    const alert = $('.weft-alert', alertDialog())
    expect(alert.getAttribute('role')).toBe('alert')
    expect(alert.textContent).toContain('Product is in an open order.')

    // Retry and succeed (focus the confirm button as a real browser click does)
    shouldFail = false
    confirmBtn().focus()
    confirmBtn().click()
    await settle()
    await new Promise((r) => setTimeout(r, 20))
    await settle()
    expect(m.exposed.deletedRecords).toHaveLength(1)
    expect($('tbody').textContent).not.toContain('Brass Lamp')
    // Focus moved to the remaining row's Delete button, not body
    const remainingDelBtn = $('button[data-weft-row-action="delete"]')
    expect(document.activeElement).toBe(remainingDelBtn)

    // Delete the last remaining row: focus moves to the "New product" button
    remainingDelBtn.focus()
    remainingDelBtn.click()
    await settle()
    confirmBtn().focus()
    confirmBtn().click()
    await settle()
    await new Promise((r) => setTimeout(r, 20))
    await settle()
    expect(document.activeElement).toBe($$('button').find((b) => b.textContent!.trim() === 'New product'))
  })

  it('moves focus to a row Delete button when deleting the last row of page 2 triggers a fallback fetch of page 1', async () => {
    const items: Product[] = Array.from({ length: 11 }, (_, i) => ({
      id: i + 1,
      name: `P${String(i + 1).padStart(2, '0')}`,
      price: i + 1,
      sale: null,
      status: 'live',
    }))
    const resource = {
      list: vi.fn(async (q: { page: number; per_page: number }) => {
        await new Promise((r) => setTimeout(r, 5))
        return {
          items: items.slice((q.page - 1) * q.per_page, q.page * q.per_page),
          total: items.length,
        }
      }),
      create: vi.fn(async (b: ProductInput) => ({ id: 99, ...b })),
      update: vi.fn(async (id: number, b: Partial<ProductInput>) => ({ ...items[0]!, id, ...b })),
      remove: vi.fn(async (id: number) => {
        const idx = items.findIndex((x) => x.id === id)
        if (idx >= 0) items.splice(idx, 1)
      }),
    }
    await cases({ resource, perPage: 10 })
    await new Promise((r) => setTimeout(r, 20))
    await settle()

    // Go to page 2 (only P11)
    const page2Btn = $<HTMLElement>('.weft-table [aria-label="Page 2"]')
    page2Btn.click()
    await new Promise((r) => setTimeout(r, 20))
    await settle()
    expect($('tbody').textContent).toContain('P11')

    const delBtn = $<HTMLElement>('button[data-weft-row-action="delete"]')
    delBtn.focus()
    delBtn.click()
    await settle()
    const confirmBtn = $$('button', $('[role="alertdialog"]', overlays()!)).find((b) => b.textContent!.trim() === 'Delete')!
    confirmBtn.focus()
    confirmBtn.click()
    await new Promise((r) => setTimeout(r, 40))
    await settle()

    expect($('tbody').textContent).toContain('P01')
    expect(document.activeElement?.getAttribute('data-weft-row-action')).toBe('delete')
  })

  it('omits New and Edit when schema (and #dialog) is absent or when create/update are absent, and omits Actions column when both update and remove are absent', async () => {
    const { resource } = makeResource()
    await cases({
      schema: undefined,
      resource: { list: resource.list, create: resource.create, update: resource.update },
    })
    expect($$('button').find((b) => b.textContent!.trim() === 'New product')).toBeUndefined()
    expect($$('thead th').map((th) => th.textContent!.trim())).toEqual(['Name', 'Price', 'Status'])
    expect($$('tbody button')).toHaveLength(0)
  })

  // perm: a resource name. Who is signed in is GET /api/auth/me (the
  // contract's Me JSON, stubbed); each test asks again with refresh().
  describe('perm', () => {
    const fetchMock = vi.fn()
    const me = (permissions: string[], role = 'member') => ({
      id: 7,
      created_at: '2026-11-28T09:00:00Z',
      updated_at: '2026-11-28T09:00:00Z',
      email: 'mia@example.com',
      name: 'Mia',
      role,
      permissions,
    })
    async function signIn(permissions: string[], role?: string) {
      vi.stubGlobal('fetch', fetchMock)
      // A fresh answer each time: a body is read once.
      fetchMock.mockImplementation(async () => new Response(JSON.stringify(me(permissions, role)), { status: 200, headers: { 'content-type': 'application/json' } }))
      const { useSession } = await import('../../src/session/session.ts')
      await useSession().refresh()
    }
    afterEach(() => vi.unstubAllGlobals())
    const newButton = () => $$('button').find((b) => b.textContent!.trim() === 'New product')
    const headers = () => $$('thead th').map((th) => th.textContent!.trim())

    it('DataTable perm hides New, Edit and Delete by permission', async () => {
      await signIn(['products:create', 'products:delete', 'products:edit', 'products:read'])
      const { resource } = makeResource()
      await cases({ resource, perm: 'products' })
      expect(newButton()).toBeDefined()
      expect($$('button[data-weft-row-action="edit"]')).toHaveLength(2)
      expect($$('button[data-weft-row-action="delete"]')).toHaveLength(2)
      unmount!()

      await signIn(['products:create', 'products:read'])
      await cases({ resource, perm: 'products' })
      expect(newButton()).toBeDefined()
      expect($$('button[data-weft-row-action]')).toHaveLength(0)
      unmount!()

      await signIn(['products:delete', 'products:read'])
      await cases({ resource, perm: 'products' })
      expect(newButton()).toBeUndefined()
      expect($$('button[data-weft-row-action="edit"]')).toHaveLength(0)
      expect($$('button[data-weft-row-action="delete"]')).toHaveLength(2)
      expect(headers()).toEqual(['Name', 'Price', 'Status', 'Actions'])
      unmount!()

      // The owner may do anything, listed or not.
      await signIn([], 'owner')
      await cases({ resource, perm: 'products' })
      expect(newButton()).toBeDefined()
      expect($$('button[data-weft-row-action]')).toHaveLength(4)
    })

    it('DataTable perm drops Actions when neither row action is left', async () => {
      await signIn(['products:read'])
      const { resource } = makeResource()
      await cases({ resource, perm: 'products' })
      expect(newButton()).toBeUndefined()
      expect(headers()).toEqual(['Name', 'Price', 'Status'])
      expect($$('tbody button')).toHaveLength(0)
      expect($('tbody').textContent).toContain('Brass Lamp')
    })

    it('follows the session after mounting', async () => {
      await signIn(['products:read'])
      const { resource } = makeResource()
      await cases({ resource, perm: 'products' })
      expect(headers()).toEqual(['Name', 'Price', 'Status'])
      await signIn(['products:edit', 'products:read'])
      await settle()
      expect(headers()).toEqual(['Name', 'Price', 'Status', 'Actions'])
      expect($$('button[data-weft-row-action="edit"]')).toHaveLength(2)
    })

    it('without perm asks nothing', async () => {
      vi.stubGlobal('fetch', fetchMock)
      fetchMock.mockClear()
      const { resource } = makeResource()
      await cases({ resource })
      expect(newButton()).toBeDefined()
      expect(fetchMock).not.toHaveBeenCalled()
    })
  })

  it('draws a 40 px lazy thumbnail for an image column and a link with the file name for a file column', async () => {
    const fileSchema: EntitySchema = {
      name: { kind: 'string', required: true },
      cover: { kind: 'object', format: 'image', nullable: true, upload: '/api/files/products/cover' },
      manual: { kind: 'object', format: 'file', nullable: true, upload: '/api/files/products/manual' },
    }
    const rows = [
      {
        id: 1,
        name: 'Brass Lamp',
        price: 48,
        sale: null,
        status: 'live',
        cover: { id: 11, name: 'lamp.png', type: 'image/png', size: 1200, url: '/api/files/11/lamp.png' },
        manual: { id: 12, name: 'lamp-manual.pdf', type: 'application/pdf', size: 3400, url: '/api/files/12/lamp-manual.pdf' },
      },
      {
        id: 2,
        name: 'Cast Kettle',
        price: 32,
        sale: null,
        status: 'draft',
        cover: null,
        manual: null,
      },
    ] as unknown as Product[]
    const { resource } = makeResource(rows)
    await cases({
      resource,
      schema: fileSchema,
      columns: [
        { key: 'cover', label: 'Cover' },
        { key: 'name', label: 'Name', rowHeader: true },
        { key: 'manual', label: 'Manual' },
      ],
    })
    const img = $<HTMLImageElement>('tbody img')
    expect(img).not.toBeNull()
    expect(img.getAttribute('src')).toBe('/api/files/11/lamp.png')
    expect(img.getAttribute('alt')).toBe('lamp.png')
    expect(img.getAttribute('loading')).toBe('lazy')
    expect(img.getAttribute('width')).toBe('40')
    expect(img.getAttribute('height')).toBe('40')

    const link = $<HTMLAnchorElement>('tbody a')
    expect(link).not.toBeNull()
    expect(link.getAttribute('href')).toBe('/api/files/12/lamp-manual.pdf')
    expect(link.textContent!.trim()).toBe('lamp-manual.pdf')
  })
})
