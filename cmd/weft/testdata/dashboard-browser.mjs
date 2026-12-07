// TestCreateTemplates runs this against the dashboard it just created and
// signed in to. Ada already has an order. A second customer is added while
// the orders page is open, just as the dashboard can add sample customers.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { openBrowser } from './browser-driver.mjs'

const [browser, base, out] = process.argv.slice(2)
const { send, close } = await openBrowser(browser, out)
try {
  const cookie = readFileSync(0, 'utf8')
  assert.equal((await send('Network.setCookie', {
    url: base, name: 'session', value: cookie.slice('session='.length), httpOnly: true,
  })).success, true)
  await send('Page.navigate', { url: base + '/orders' })
  const result = await send('Runtime.evaluate', {
    expression: '(' + checkDashboard.toString() + ')()', awaitPromise: true, returnByValue: true,
  })
  if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description ?? result.exceptionDetails.text)
  assert.equal(result.result.value, true)
} finally {
  close()
}

async function checkDashboard() {
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
  async function waitFor(label, find) {
    for (const end = Date.now() + 10000; Date.now() < end; await sleep(25)) {
      const value = find()
      if (value) return value
    }
    throw new Error('Timed out waiting for ' + label)
  }
  const button = (label) => [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
  const dialog = () => document.querySelector('[role=dialog]')
  const option = (name) => [...document.querySelectorAll('[role=option]')].find((o) => o.textContent.includes(name))
  await waitFor('Ada in the orders table', () => document.querySelector('a[href="/customers/1"]')?.textContent === 'Ada')
  const added = await fetch('/api/customers', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: 'Birch' }),
  })
  if (added.status !== 201) throw new Error('Adding Birch returned ' + added.status)
  button('New order').click()
  const picker = await waitFor('the customer picker', () => dialog()?.querySelector('[role=combobox]:not(:disabled)'))
  picker.click()
  const birch = await waitFor('Birch in the current order form', () => option('Birch'))
  birch.click()
  await waitFor('the chosen customer', () => picker.textContent.includes('Birch'))
  button('Cancel').click()
  await waitFor('the order form to close', () => !dialog())

  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }))
  const input = await waitFor('keyboard search', () => dialog()?.querySelector('input'))
  const type = (value) => {
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  // Hold Ada's real response until the term changes, before the debounce for
  // Birch expires. Only the current term may supply a keyboard destination.
  const original = window.fetch
  let release
  const hold = new Promise((resolve) => { release = resolve })
  let ready = false
  window.fetch = async (...args) => {
    const response = await original(...args)
    if (new URL(response.url).searchParams.get('q') === 'Ada') {
      const body = await response.text()
      ready = true
      await hold
      return new Response(body, { headers: response.headers, status: response.status })
    }
    return response
  }
  try {
    type('Ada')
    await waitFor('the first search to return', () => ready)
    type('Birch')
    release()
    await sleep(0)
    if (option('Ada')) throw new Error('The palette showed Ada after the search changed to Birch')
    await waitFor('Birch in keyboard search', () => option('Birch'))
  } finally {
    release()
    window.fetch = original
  }
  dialog().querySelector('button[aria-label="Close"]').click()
  await waitFor('keyboard search to close', () => !dialog())

  // A directory larger than a page must still offer its last customer.
  for (let n = 1; n <= 51; n++) {
    const name = 'Shop ' + String(n).padStart(2, '0')
    const response = await fetch('/api/customers', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name }),
    })
    if (response.status !== 201) throw new Error('Adding ' + name + ' returned ' + response.status)
  }
  button('New order').click()
  const lookup = await waitFor('customer search', () => dialog()?.querySelector('button[aria-haspopup="dialog"]:not(:disabled).weft-select__trigger'))
  lookup.click()
  const search = await waitFor('the customer search field', () => document.querySelector('input[placeholder="Search customers"]'))
  search.value = 'Shop 51'
  search.dispatchEvent(new Event('input', { bubbles: true }))
  const last = await waitFor('a customer outside the first page', () => option('Shop 51'))
  last.click()
  await waitFor('the chosen customer outside the first page', () => lookup.textContent.includes('Shop 51'))
  return true
}
