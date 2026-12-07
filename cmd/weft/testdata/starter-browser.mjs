// Drive the first action of a freshly generated template. The temporary
// owner's password comes from stdin and stays out of command lines and logs.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { openBrowser } from './browser-driver.mjs'

const [browser, base, directory, kind] = process.argv.slice(2)
const password = readFileSync(0, 'utf8')
const { send, close } = await openBrowser(browser, directory)
async function evaluate(expression) {
  const result = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })
  if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description ?? result.exceptionDetails.text)
  return result.result.value
}
async function waitFor(label, expression) {
  for (const until = Date.now() + 12000; Date.now() < until;) {
    if (await evaluate(expression)) return
    await new Promise((resolve) => setTimeout(resolve, 50))
  }
  throw new Error('Timed out waiting for ' + label)
}
// An island has hydrated once its props, a JSON script, are read and gone.
const hydrated = '!document.querySelector("weft-island > script[type=\'application/json\']")'
async function navigate(path) {
  await send('Page.navigate', { url: base + path })
  await waitFor(path, 'location.pathname === ' + JSON.stringify(path) + ' && document.readyState === "complete"')
}

try {
  if (['app', 'saas', 'dashboard'].includes(kind)) {
    await navigate('/login')
    await waitFor('hydrated login', 'document.querySelector("input[type=password]") && !document.querySelector("weft-island > script[type=\'application/json\']")')
    await evaluate('(' + signIn.toString() + ')(' + JSON.stringify(password) + ')')
    const destination = { app: '/workspace', dashboard: '/', saas: '/app' }[kind]
    const marker = { app: 'Active sessions', dashboard: 'Add sample orders', saas: 'Add your first customer' }[kind]
    await waitFor('the signed-in ' + kind + ' dashboard', 'location.pathname === ' + JSON.stringify(destination) + ' && document.body.innerText.includes(' + JSON.stringify(marker) + ')')
    if (kind === 'saas') {
      await evaluate(`document.querySelector('a[href="/app/customers"]').click()`)
      await waitFor('the customer directory', 'document.body.innerText.includes("New customer")')
      await waitFor('the customer directory hydrated', hydrated)
      await evaluate('(' + saasCustomer + ')((' + pageKit + ')())')
      await navigate('/app')
      await waitFor('the orders hydrated', hydrated)
      await evaluate('(' + saasOrder + ')((' + pageKit + ')())')
    }
    if (kind === 'saas' || kind === 'dashboard') {
      // At a phone's width the same pages adapt from inside: nothing makes the
      // page scroll sideways, and the work is still on screen.
      await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 2, mobile: true })
      await navigate(destination)
      await waitFor('the ' + kind + ' dashboard at a phone width', 'document.body.innerText.includes(' + JSON.stringify(kind === 'saas' ? 'Mark packed' : marker) + ')')
      const overflow = await evaluate('document.documentElement.scrollWidth - innerWidth')
      assert.ok(overflow <= 0, 'the ' + kind + ' dashboard is ' + overflow + 'px wider than a 390px phone')
    }
  } else {
    await navigate('/')
    if (kind === 'blank') {
      await waitFor('the Go response', 'document.body.innerText.includes("Hello from Go")')
    } else if (kind === 'docs') {
      await evaluate(`document.querySelector('a[href="/docs/guides/write-a-page"]').click()`)
      await waitFor('the Markdown guide and adjacent page', 'document.querySelector("h1")?.textContent === "Write a page" && document.querySelector("a[rel=next]")')
    } else if (kind === 'landing') {
      await evaluate(`document.querySelector('a[href="/contact?plan=Shop"]').click()`)
      await waitFor('the selected enquiry plan', `document.querySelector('[role=combobox]')?.textContent.includes('Shop')`)
      assert.equal(await evaluate('location.search'), '?plan=Shop')
    }
  }
} finally {
  close()
}

// pageKit runs in the page and gives saasCustomer and saasOrder what they share.
function pageKit() {
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
  return {
    async waitFor(label, find) {
      for (const end = Date.now() + 10000; Date.now() < end; await sleep(25)) {
        const value = find()
        if (value) return value
      }
      throw new Error('Timed out waiting for ' + label)
    },
    button: (label, within = document) => [...within.querySelectorAll('button')].find((b) => b.textContent.trim() === label),
    dialog: () => document.querySelector('[role=dialog]'),
    type(input, value) {
      input.value = value
      input.dispatchEvent(new Event('input', { bubbles: true }))
    },
  }
}

// saasCustomer runs in the page, on the SaaS customer directory: it adds a customer.
async function saasCustomer({ waitFor, button, dialog, type }) {
  button('New customer').click()
  type(await waitFor('the customer form', () => dialog()?.querySelector('input')), 'Corner Bakery')
  button('Create', dialog()).click()
  await waitFor('the new customer in the directory', () => !dialog() && document.querySelector('table')?.innerText.includes('Corner Bakery'))
}

// saasOrder runs on the orders: it takes an order for that customer, marks it
// paid, and sees the order counted as one to pack.
async function saasOrder({ waitFor, button, dialog, type }) {
  await waitFor('the orders', () => button('New order'))
  button('New order').click()
  const lookup = await waitFor('the customer search', () => dialog()?.querySelector('button[aria-haspopup="dialog"]:not(:disabled)'))
  lookup.click()
  type(await waitFor('the customer search field', () => document.querySelector('input[placeholder="Search customers"]')), 'Corner')
  const option = await waitFor('the customer among the choices', () => [...document.querySelectorAll('[role=option]')].find((o) => o.textContent.includes('Corner Bakery')))
  option.click()
  await waitFor('the chosen customer', () => lookup.textContent.includes('Corner Bakery'))
  button('Create', dialog()).click()
  await waitFor('the order, waiting for payment', () => !dialog() && document.querySelector('table')?.innerText.includes('Corner Bakery') && button('Mark paid'))
  button('Mark paid').click()
  await waitFor('the order marked paid', () => button('Mark packed') && !button('Mark paid'))
  const toPack = [...document.querySelectorAll('.weft-stat-card')].find((c) => c.innerText.includes('To pack'))
  await waitFor('one order to pack', () => /\b1\b/.test(toPack?.innerText ?? ''))
}

function signIn(password) {
  for (const [type, value] of [['email', 'ana@example.org'], ['password', password]]) {
    const input = document.querySelector('input[type=' + type + ']')
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  document.querySelector('button[type=submit]').click()
}
