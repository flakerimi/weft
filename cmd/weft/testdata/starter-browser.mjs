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

function signIn(password) {
  for (const [type, value] of [['email', 'ana@example.org'], ['password', password]]) {
    const input = document.querySelector('input[type=' + type + ']')
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  document.querySelector('button[type=submit]').click()
}
