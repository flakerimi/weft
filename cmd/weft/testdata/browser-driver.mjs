// Open an isolated headless Chrome tab for the generated-app browser tests.
import { spawn } from 'node:child_process'
import { mkdirSync, openSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

export async function openBrowser(browserPath, out) {
  const profile = join(out, 'profile')
  mkdirSync(profile, { recursive: true })
  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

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
  ws.addEventListener('message', (event) => {
    const message = JSON.parse(event.data)
    const reply = waiting.get(message.id)
    if (reply) {
      waiting.delete(message.id)
      reply(message)
    }
  })
  function send(method, params = {}, sessionId) {
    return new Promise((resolve, reject) => {
      const id = ++seq
      waiting.set(id, (m) => m.error ? reject(new Error(method + ': ' + m.error.message)) : resolve(m.result))
      ws.send(JSON.stringify({ id, method, params, sessionId }))
    })
  }
  function close() {
    ws.close()
    quit()
  }
  return { ws, send, close }
}
