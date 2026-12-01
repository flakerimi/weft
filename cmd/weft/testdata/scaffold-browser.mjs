// Drives an app weft create made, with a products resource weft scaffold
// wrote (weft scaffold product name:string:required:unique price:float:min=0
// sale:float:nullable status:enum=draft,live:required tags:many_to_many
// launch_on:date ends_at:datetime user:belongs_to:nullable), in a real browser (headless Chrome or
// Chromium, over the DevTools protocol, in America/New_York), as a person
// would: the setup link, the table, New product, the record's page, Edit, a
// datetime's edit undone and a cancelled one, and Delete. It fails on the
// first step that does not show what it should. cmd/weft/scaffold_test.go
// (TestScaffoldedPagesInBrowser) runs it against the built binary. The
// driver is examples/shop/test/browser.mjs's.
//
// Usage: node scaffold-browser.mjs <browser> <base url> <setup link> <out folder>
// The out folder gets the browser's profile and a screenshot of each step.
import { spawn } from 'node:child_process'
import { mkdirSync, openSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const [browserPath, base, setupLink, out, appBin] = process.argv.slice(2)
if (!out) {
  console.error('usage: node scaffold-browser.mjs <browser> <base url> <setup link> <out folder> [<app binary>]')
  process.exit(2)
}
const origin = new URL(base).origin
const appPort = new URL(base).port
const profile = join(out, 'profile')
mkdirSync(profile, { recursive: true })
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
let restartedServer
process.on('exit', () => { try { restartedServer?.kill('SIGKILL') } catch {} })

// A 1x1 PNG for testing the cover:image field.
const coverPng = join(out, 'cover.png')
writeFileSync(coverPng, Buffer.from(
  '89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c489' +
  '0000000a49444154789c63000100000500010d0a2db40000000049454e44ae426082',
  'hex',
))

// Port 0: the browser picks a free port and writes it to DevToolsActivePort.
// Its own output goes to browser.log in the out folder, and is shown when it
// fails to start, so a crash or a missing library says what it was.
const browserLog = join(out, 'browser.log')
const logFd = openSync(browserLog, 'w')
const browser = spawn(browserPath, [
  '--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`,
  '--no-first-run', '--no-default-browser-check', '--window-size=1200,900', 'about:blank',
], { stdio: ['ignore', logFd, logFd] })
let browserExit
browser.on('exit', (code, signal) => { browserExit = code ?? signal })
const quit = () => browser.kill()
process.on('exit', quit)
// The test that runs this stops its process group on a timeout; the browser
// is in the group too, and goes with it.
process.on('SIGTERM', () => process.exit(1))

// browserFailed prints the browser's own output and fails with what went wrong.
function browserFailed(what) {
  let log = ''
  try { log = readFileSync(browserLog, 'utf8').trim().split('\n').slice(-40).join('\n') } catch {}
  console.error(`the browser's output (${browserLog}):\n${log || '(none)'}`)
  throw new Error(`the browser at ${browserPath} ${what}; check that it starts headless on this machine`)
}

// A loaded machine (a CI runner, just after a build) can take well over ten
// seconds to start the browser: wait up to a minute for its port, unless it
// exits first.
let port
for (let i = 0; i < 1200 && !port && browserExit === undefined; i++) {
  try { port = readFileSync(join(profile, 'DevToolsActivePort'), 'utf8').split('\n')[0] } catch { await sleep(50) }
}
if (!port) browserFailed(browserExit === undefined ? 'opened no debugging port within 60 s' : `exited (${browserExit}) before it opened its debugging port`)
// A slow machine may not have opened its first tab by the time the debugging
// port answers, or open none, or drop the first ask: from two seconds on, ask
// for one every two seconds, for up to a minute.
let page
for (let i = 0; i < 600 && !page && browserExit === undefined; i++) {
  try { page = (await (await fetch(`http://127.0.0.1:${port}/json/list`, { signal: AbortSignal.timeout(2000) })).json()).find((t) => t.type === 'page') } catch {}
  if (!page && i >= 20 && i % 20 === 0) {
    try { await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, { method: 'PUT', signal: AbortSignal.timeout(2000) }) } catch {}
  }
  if (!page) await sleep(100)
}
if (!page) browserFailed(browserExit === undefined ? 'gave no page to drive within 60 s' : `exited (${browserExit}) before it gave a page to drive`)
const ws = new WebSocket(page.webSocketDebuggerUrl)
await new Promise((resolve, reject) => { ws.addEventListener('open', resolve); ws.addEventListener('error', reject) })

let seq = 0
const waiting = new Map()
const logs = []
const requests = []
const held = []
// Requests to answer as a server out of reach would: their URLs contain one of these.
const unreachableUrls = new Set()
ws.addEventListener('message', (ev) => {
  const m = JSON.parse(ev.data)
  if (m.id && waiting.has(m.id)) { waiting.get(m.id)(m); waiting.delete(m.id) }
  switch (m.method) {
    case 'Runtime.consoleAPICalled':
      if (m.params.type === 'error' || m.params.type === 'warning') logs.push(`console.${m.params.type}: ${m.params.args.map((a) => a.value ?? a.description).join(' ')}`)
      break
    case 'Runtime.exceptionThrown':
      logs.push(`exception: ${m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text}`)
      break
    case 'Network.requestWillBeSent':
      requests.push({ url: m.params.request.url, method: m.params.request.method, type: m.params.type, body: m.params.request.postData ?? '' })
      break
    case 'Fetch.requestPaused':
      if ([...unreachableUrls].some((u) => m.params.request.url.includes(u))) {
        ws.send(JSON.stringify({ id: ++seq, method: 'Fetch.failRequest', params: { requestId: m.params.requestId, errorReason: 'ConnectionRefused' } }))
      } else held.push(m.params.requestId)
      break
  }
})
const send = (method, params = {}) => new Promise((resolve, reject) => {
  const id = ++seq
  waiting.set(id, (m) => (m.error ? reject(new Error(`${method}: ${m.error.message}`)) : resolve(m.result)))
  ws.send(JSON.stringify({ id, method, params }))
})
await send('Runtime.enable')
await send('Page.enable')
await send('Network.enable')
await send('DOM.enable')
// A zone whose clocks go back an hour on 2026-11-01, so 1:30 AM comes twice.
await send('Emulation.setTimezoneOverride', { timezoneId: 'America/New_York' })

const helpers = `
  window.__t = {
    text: () => document.body.innerText,
    byLabel(label, root = document) {
      const l = [...root.querySelectorAll('label')].find((x) => x.textContent.trim().replace(/\\s*\\*$/, '') === label)
      return l && (l.htmlFor ? document.getElementById(l.htmlFor) : l.querySelector('input'))
    },
    button(label, root = document) {
      return [...root.querySelectorAll('button')].find((b) => (b.getAttribute('aria-label') || b.textContent).trim() === label)
    },
    dialog: () => document.querySelector('[role=dialog][aria-modal=true], [role=alertdialog]'),
    // Hydration takes the island's props script out.
    live(id) {
      const el = document.querySelector('weft-island[data-id="' + id + '"]')
      return !!el && !el.querySelector(':scope > script[type="application/json"]')
    },
  }`
async function evaluate(expr) {
  const r = await send('Runtime.evaluate', { expression: `(async () => { ${helpers}; return (${expr}) })()`, awaitPromise: true, returnByValue: true })
  if (r.exceptionDetails) throw new Error(`${expr}: ${r.exceptionDetails.exception?.description}`)
  return r.result.value
}
let shots = 0
async function shot(name) {
  const { data } = await send('Page.captureScreenshot', { format: 'png' })
  writeFileSync(join(out, `${String(++shots).padStart(2, '0')}-${name}.png`), Buffer.from(data, 'base64'))
}
async function fail(why) {
  await shot('FAILED').catch(() => {})
  const where = await evaluate('location.href + "\\n" + document.body.innerText').catch(() => '?')
  throw new Error(`${why}\npage: ${where}\n${logs.join('\n')}`)
}
async function waitFor(what, expr, ms = 10000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) {
    try { if (await evaluate(expr)) return } catch {}
  }
  await fail(`waited ${ms} ms for ${what}: ${expr}`)
}
async function go(url, ready = 'complete') {
  await send('Page.navigate', { url })
  await waitFor(`${url} to load`, ready === 'complete' ? `document.readyState === 'complete'` : `document.readyState !== 'loading'`)
}
async function type(expr, text) {
  await evaluate(`(() => { const el = ${expr}; el.focus(); el.select?.(); return true })()`)
  await send('Input.insertText', { text })
  await evaluate(`(() => { const el = ${expr}; el.dispatchEvent(new Event('change', { bubbles: true })); el.blur(); return true })()`)
}
// press sends a key to the element expr names, as the keyboard would.
const keyCodes = { ArrowUp: 38, ArrowDown: 40, Backspace: 8 }
async function press(expr, key) {
  if (!(await evaluate(`(() => { const el = ${expr}; if (!el) return false; el.focus(); return true })()`))) await fail(`nothing to press ${key} on: ${expr}`)
  for (const type of ['rawKeyDown', 'keyUp']) {
    await send('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: keyCodes[key], nativeVirtualKeyCode: keyCodes[key] })
  }
  await sleep(50)
}
async function click(expr) {
  if (!(await evaluate(`(() => { const el = ${expr}; if (!el) return false; el.click(); return true })()`))) await fail(`nothing to click: ${expr}`)
}
async function chooseFile(selector, filePath) {
  const { root } = await send('DOM.getDocument')
  const { nodeId } = await send('DOM.querySelector', { nodeId: root.nodeId, selector })
  if (!nodeId) await fail(`no file input matching ${selector}`)
  await send('DOM.setFileInputFiles', { nodeId, files: [filePath] })
}
const step = (s) => console.log(`- ${s}`)
const password = 'a password for the owner'
const dialogButton = (label) => `__t.button('${label}', __t.dialog())`
const submitIn = `__t.dialog().querySelector('button[type=submit]')`

step('the setup link sets the owner up and signs them in')
await go(setupLink)
await waitFor('the setup form, live', `__t.live('SetupForm') && __t.byLabel('Password')`)
await type(`__t.byLabel('Password')`, password)
await click(`__t.button('Set up the owner')`)
await waitFor('the front page after setup', `location.pathname === '/'`)

step('the products table, empty')
await evaluate(`fetch('/api/tags', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: 'Lighting' }) }).then((r) => r.json())`)
await go(`${base}/products`)
await waitFor('the table', `__t.live('ProductsTable') && __t.text().includes('No products')`)
await shot('products-empty')

// The owner has no name after setup: a user is shown by email then.
const ownerEmail = await evaluate(`fetch('/api/auth/me').then((r) => r.json()).then((u) => u.name === '' && u.email)`)
if (!ownerEmail) await fail('the owner has a name, or /api/auth/me did not answer')

step('New product: Lamp, 30, live, with tag Lighting, the owner its user, and a cover')
await click(`__t.button('New product')`)
await waitFor('the dialog', `__t.dialog() && __t.byLabel('Name', __t.dialog())`)
await sleep(200)
await type(`__t.byLabel('Name', __t.dialog())`, 'Lamp')
await type(`__t.byLabel('Price', __t.dialog())`, '30')
await click(`[...__t.dialog().querySelectorAll('label')].find((l) => l.textContent.trim() === 'Live')`)
await click(`__t.byLabel('Tags', __t.dialog())`)
await waitFor('the tags list', `document.querySelector('[role=option]')?.textContent.includes('Lighting')`)
await click(`[...document.querySelectorAll('[role=option]')].find((o) => o.textContent.includes('Lighting'))`)
await click(`__t.byLabel('Tags', __t.dialog())`)
await click(`__t.byLabel('User', __t.dialog())`)
await waitFor('the users list', `[...document.querySelectorAll('[role=option]')].some((o) => o.textContent.includes('${ownerEmail}'))`)
await click(`[...document.querySelectorAll('[role=option]')].find((o) => o.textContent.includes('${ownerEmail}'))`)
await chooseFile('[role=dialog] input[type=file]', coverPng)
await waitFor('the cover uploaded', `__t.dialog().querySelector('[data-status="done"]')`)
await click(submitIn)
await waitFor('Lamp in the table, its user by email, and its cover thumbnail', `!__t.dialog() && [...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp') && __t.text().includes('${ownerEmail}') && !!document.querySelector('img.weft-table__thumb[alt="cover.png"]')`)
const coverUrl = await evaluate(`document.querySelector('img.weft-table__thumb[alt="cover.png"]')?.getAttribute('src')`)
if (!coverUrl || !coverUrl.startsWith('/api/files/products/')) await fail(`unexpected cover URL: ${coverUrl}`)
if ((await evaluate(`fetch(${JSON.stringify(coverUrl)}).then((r) => r.status)`)) !== 200) await fail(`signed-in GET ${coverUrl} was not 200`)
if ((await fetch(`${base}${coverUrl}`)).status !== 401) await fail(`signed-out GET ${coverUrl} was not 401`)
await shot('products-lamp')

step('a second Lamp is refused on the name field')
await click(`__t.button('New product')`)
await waitFor('the dialog', `__t.dialog() && __t.byLabel('Name', __t.dialog())`)
await sleep(200)
await type(`__t.byLabel('Name', __t.dialog())`, 'Lamp')
await click(submitIn)
await waitFor('the field error', `__t.dialog() && __t.dialog().innerText.includes('This is already taken.')`)
await click(dialogButton('Cancel'))
await waitFor('the dialog closed', `!__t.dialog()`)

step('search finds Lamp, and not a word it lacks')
await type(`document.querySelector('input[type=search]')`, 'zzz')
await waitFor('nothing found', `__t.text().includes('No products')`)
await type(`document.querySelector('input[type=search]')`, 'lam')
await waitFor('Lamp found', `[...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp')`)

step('Edit Lamp: price 42, keeping its tags without resending tag_ids')
// The row's actions are named for their row; their text stays Edit and Delete.
if (!(await evaluate(`__t.button('Edit Lamp')?.textContent.includes('Edit')`))) await fail('the Edit button is not named Edit Lamp, or does not say Edit')
const reqCountBeforeEdit = requests.length
await click(`__t.button('Edit Lamp')`)
await waitFor('the edit dialog', `__t.dialog() && __t.byLabel('Price', __t.dialog())`)
await sleep(200)
await type(`__t.byLabel('Price', __t.dialog())`, '42')
await click(submitIn)
await waitFor('the new price', `!__t.dialog() && __t.text().includes((42).toLocaleString()) && !__t.text().includes('30')`)
const patchReq = requests.slice(reqCountBeforeEdit).find((r) => r.method === 'PATCH' && r.url.includes('/api/products/'))
if (!patchReq || patchReq.body.includes('tag_ids')) await fail(`expected PATCH /api/products/:id without tag_ids, got: ${JSON.stringify(patchReq)}`)

// Codex's two cases, on a datetime the server keeps to the millisecond, in
// the second 1:30 AM of the night the clocks go back.
step('an edit undone on the minute keeps the stored instant, seconds and occurrence')
if (!(await evaluate(`Intl.DateTimeFormat().resolvedOptions().timeZone`)).includes('New_York')) await fail('the browser is not in America/New_York')
const stored = '2026-11-01T06:30:45.123Z'
const lampId = await evaluate(`fetch('/api/products?q=Lamp').then((r) => r.json()).then((l) => l.items[0].id)`)
const set = await evaluate(`fetch('/api/products/${lampId}', { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ends_at: '${stored}' }) }).then((r) => r.status)`)
if (set !== 200) await fail(`PATCH ends_at answered ${set}`)
const endsAt = async () => evaluate(`fetch('/api/products/${lampId}').then((r) => r.json()).then((p) => p.ends_at)`)
const sameInstant = (v) => typeof v === 'string' && Date.parse(v) === Date.parse(stored) && v.includes('06:30:45.123')
await go(`${base}/products`)
await waitFor('the table', `__t.live('ProductsTable') && [...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp')`)
const minute = `__t.dialog().querySelector('.weft-input-time__segment[data-segment=minute]')`
const timeShown = `[...__t.dialog().querySelectorAll('.weft-input-time__segment')].map((s) => s.textContent.trim()).join(' ')`
await click(`__t.button('Edit Lamp')`)
await waitFor('the edit dialog at 1:30 AM', `__t.dialog() && ${timeShown} === '1 30 AM'`)
await sleep(200)
await press(minute, 'ArrowUp')
await waitFor('the minute up', `${timeShown} === '1 31 AM'`)
await press(minute, 'ArrowDown')
await waitFor('the minute back', `${timeShown} === '1 30 AM'`)
const reqCountBeforeUndo = requests.length
await type(`__t.byLabel('Price', __t.dialog())`, '43')
await click(submitIn)
await waitFor('the price 43', `!__t.dialog() && __t.text().includes((43).toLocaleString())`)
const undoReq = requests.slice(reqCountBeforeUndo).find((r) => r.method === 'PATCH' && r.url.includes('/api/products/'))
if (!undoReq || undoReq.body.includes('ends_at') || !undoReq.body.includes('price')) await fail(`expected PATCH /api/products/:id with the price and no ends_at, got: ${JSON.stringify(undoReq)}`)
const afterUndo = await endsAt()
if (!sameInstant(afterUndo)) await fail(`ends_at read back as ${afterUndo}, want ${stored}`)

step('a cancelled edit of the minute leaves the stored time shown on reopening')
await click(`__t.button('Edit Lamp')`)
await waitFor('the edit dialog at 1:30 AM', `__t.dialog() && ${timeShown} === '1 30 AM'`)
await sleep(200)
await press(minute, 'Backspace')
await press(minute, 'Backspace')
await waitFor('the minute cleared', `${minute}.dataset.placeholder === 'true'`)
await click(dialogButton('Cancel'))
await waitFor('the dialog closed', `!__t.dialog()`)
await click(`__t.button('Edit Lamp')`)
await waitFor('the edit dialog', `__t.dialog() && ${minute}`)
await sleep(500)
const reopened = await evaluate(timeShown)
if (reopened !== '1 30 AM') await fail(`the reopened dialog shows the time ${JSON.stringify(reopened)}, want 1 30 AM`)
await click(dialogButton('Cancel'))
await waitFor('the dialog closed', `!__t.dialog()`)
const afterCancel = await endsAt()
if (!sameInstant(afterCancel)) await fail(`ends_at read back as ${afterCancel} after a cancel, want ${stored}`)

step("Lamp's page")
await click(`[...document.querySelectorAll('a')].find((a) => a.textContent.trim() === 'Lamp')`)
await waitFor('the record page with its tag and cover', `/^\\/products\\/[1-9][0-9]*$/.test(location.pathname) && __t.live('ProductView') && __t.text().includes('Price: 43') && __t.text().includes('Tags: Lighting') && __t.text().includes('User: ${ownerEmail}') && __t.text().includes('Cover: cover.png')`)
await shot('product-lamp')
await go(`${base}/products/0x2a`)
await waitFor('no record for an id that only looks like one', `__t.text().includes('No product has that id.')`)

step('in a second tab, the products table shows a product created in the first within 2 s')
await go(`${base}/products`)
await waitFor('the table', `__t.live('ProductsTable') && [...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp')`)
const { targetId: tab2Id } = await send('Target.createTarget', { url: `${base}/products` })
const { sessionId: tab2Session } = await send('Target.attachToTarget', { targetId: tab2Id, flatten: true })
const sendTab2 = (method, params = {}) => new Promise((resolve, reject) => {
  const id = ++seq
  waiting.set(id, (m) => (m.error ? reject(new Error(`${method}: ${m.error.message}`)) : resolve(m.result)))
  ws.send(JSON.stringify({ id, method, params, sessionId: tab2Session }))
})
await sendTab2('Runtime.enable')
const evalTab2 = async (expr) => {
  const r = await sendTab2('Runtime.evaluate', { expression: `(async () => { ${helpers}; return (${expr}) })()`, awaitPromise: true, returnByValue: true })
  return r.result?.value
}
for (const end = Date.now() + 10000; Date.now() < end; await sleep(50)) {
  if (await evalTab2(`__t.live('ProductsTable') && [...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp')`)) break
}
await sleep(200)
const stoolStatus = await evaluate(`fetch('/api/products', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: 'Stool', price: 15, status: 'live' }) }).then((r) => r.status)`)
if (stoolStatus !== 201) await fail(`creating Stool in tab 1 answered ${stoolStatus}`)
let sawStool = false
for (const end = Date.now() + 2000; Date.now() < end; await sleep(50)) {
  if (await evalTab2(`[...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Stool')`)) {
    sawStool = true
    break
  }
}
if (!sawStool) await fail('the second tab did not show Stool within 2 s')
await send('Target.closeTarget', { targetId: tab2Id })
await waitFor('Stool in the first tab too', `[...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Stool')`, 2000)

if (appBin) {
  step('after the server restarts, the table re-reads once, via reset')
  const stoolId = await evaluate(`fetch('/api/products?q=Stool').then((r) => r.json()).then((l) => l.items[0].id)`)
  const countListGets = () => requests.filter((r) => r.method === 'GET' && r.url.includes('/api/products?')).length
  const listBeforeRestart = countListGets()
  // Stop the running Go server on appPort and start a new instance of appBin on the same port.
  const lsof = spawn('lsof', ['-ti', `tcp:${appPort}`, '-sTCP:LISTEN'])
  let pids = ''
  for await (const chunk of lsof.stdout) pids += chunk
  for (const pid of pids.trim().split(/\s+/).filter(Boolean)) {
    try { process.kill(Number(pid), 'SIGTERM') } catch {}
  }
  for (const end = Date.now() + 5000; Date.now() < end; await sleep(50)) {
    try { await fetch(`${base}/api/hello`, { signal: AbortSignal.timeout(200) }) } catch { break }
  }
  restartedServer = spawn(appBin, [], { env: { ...process.env, PORT: appPort }, stdio: 'ignore' })
  for (const end = Date.now() + 10000; Date.now() < end; await sleep(50)) {
    try {
      if ((await fetch(`${base}/api/hello`, { signal: AbortSignal.timeout(500) })).status === 200) break
    } catch {}
  }
  for (const end = Date.now() + 10000; Date.now() < end && countListGets() <= listBeforeRestart; await sleep(100)) {}
  await sleep(500)
  const listAfterRestart = countListGets()
  if (listAfterRestart !== listBeforeRestart + 1) {
    await fail(`expected 1 table re-read via reset after restart, got ${listAfterRestart - listBeforeRestart}`)
  }
  const delStool = await evaluate(`fetch('/api/products/${stoolId}', { method: 'DELETE' }).then((r) => r.status)`)
  if (delStool !== 204) await fail(`DELETE Stool answered ${delStool}`)
  await waitFor('Stool removed from the table', `![...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Stool')`)
} else {
  const stoolId = await evaluate(`fetch('/api/products?q=Stool').then((r) => r.json()).then((l) => l.items[0].id)`)
  await evaluate(`fetch('/api/products/${stoolId}', { method: 'DELETE' })`)
  await waitFor('Stool removed from the table', `![...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Stool')`)
}

step('Delete Lamp')
await go(`${base}/products`)
await waitFor('the table', `__t.live('ProductsTable') && [...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Lamp')`)
await click(`__t.button('Delete Lamp')`)
await waitFor('the confirmation', `__t.dialog() && __t.dialog().innerText.includes('Lamp')`)
await click(dialogButton('Delete'))
await waitFor('the table empty again', `!__t.dialog() && __t.text().includes('No products')`)
await shot('products-empty-again')

if (logs.length > 0) await fail(`the console said:\n${logs.join('\n')}`)
console.log('ok')
process.exit(0)
