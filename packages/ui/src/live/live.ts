// Live data: the app's events, as Warp's live module streams them from
// GET /api/live, shared by every island of a page. However many components
// call useLive, the page holds one EventSource, for the union of their
// topics; it opens a microtask after the mounts that asked, so the users of
// one render share the first, and it is closed when the last user unmounts.
// The state is this module's, and the module imports only vue and the
// session, so every island shares it through one small chunk. DataTable
// loads it through load.ts, only once one with `live` has mounted.
//
// The stream (warp/live): every frame has an id `<boot>-<n>`, starting with
// `event: ready` (`data: {}`), which sets the initial cursor; a business event
// is `event: <topic>.<action>` with JSON data; `reset` says what was missed is
// gone (another boot, or older than the server keeps), so a user re-reads.
// The browser reconnects a stream that drops by itself, sending
// Last-Event-ID, which the server prefers; `last=` is set only on a source
// this module opens anew, when the topics change or after a failure. If a
// replacement source must ever be opened with no cursor while subscribers
// exist, every subscriber's onReset is called once it connects.
//
// EventSource never retries an answer that is not a 200 stream, and does
// not say which it was: after one, a probe asks the same URL and reads the
// status. A 401 or 403 calls sessionEnded() and stops live data for the
// page; a 404 (a topic the app does not declare, or LIVE=off) stops it and
// says so; anything else (a 503 past LIVE_MAX_STREAMS, a server that is
// down) opens a new source after 1, 2, 4, then 8 s.
import { onMounted, onScopeDispose, readonly, ref, shallowRef, type Ref } from 'vue'
import { sessionEnded } from '../session/session.ts'

/** One event of the stream: `id` is the `<n>` of its `<boot>-<n>` id, `name` is `<topic>.<action>`, `data` its parsed JSON. */
export interface LiveEvent {
  id: number
  name: string
  topic: string
  data: unknown
}

export interface LiveOptions {
  /** Called on `reset`: events were missed (the server restarted, or the page was away too long); read the data again. */
  onReset?: () => void
}

/** The actions a store emits on its table's topic. */
const STORE_ACTIONS = ['created', 'updated', 'deleted', 'changed']
/** The waits before opening again after a failure, in ms: 1, 2, 4, then 8 s. */
const BACKOFF = [1000, 2000, 4000, 8000]
const CLOSED = 2

interface User {
  topics: string[]
  names: string[]
  on: (e: LiveEvent) => void
  onReset?: () => void
}

const users = new Set<User>()
const connected = ref(false)
const shownConnected = readonly(connected)
/** The page's source, and the topics it was opened for. */
let source: EventSource | null = null
let sourceTopics = ''
/** The event names listened for on `source`. */
let heard = new Set<string>()
/** The newest `<boot>-<n>` id seen, sent as last= when a source is opened anew. */
let lastId = ''
/** True after the page's first source has been opened since users arrived (cleared when the last user goes). */
let hadSource = false
let failures = 0
let waiting: ReturnType<typeof setTimeout> | undefined
let probing: AbortController | undefined
/** Set after a 401, 403 or 404: no source opens again until every user has gone. */
let stopped = false
let syncing = false

const inBrowser = () => typeof window !== 'undefined'

/** What a topic given to useLive asks for: `products` is its store's four actions, `sales.recorded` that one name. */
function parse(spec: string): { topic: string; names: string[] } {
  const dot = spec.indexOf('.')
  if (dot > 0) return { topic: spec.slice(0, dot), names: [spec] }
  return { topic: spec, names: STORE_ACTIONS.map((a) => `${spec}.${a}`) }
}

function wanted(): { topics: string[]; names: Set<string> } {
  const topics = new Set<string>()
  const names = new Set<string>()
  for (const u of users) {
    for (const t of u.topics) topics.add(t)
    for (const n of u.names) names.add(n)
  }
  return { topics: [...topics].sort(), names }
}

const urlOf = (topics: string[]) => `/api/live?${topics.map((t) => `topic=${encodeURIComponent(t)}`).join('&')}`

function onFrame(e: MessageEvent) {
  if (e.currentTarget && e.currentTarget !== source) return
  if (e.lastEventId) lastId = e.lastEventId
  if (e.type === 'ready') return
  if (e.type === 'reset') {
    for (const u of [...users]) u.onReset?.()
    return
  }
  let data: unknown = e.data
  try {
    data = JSON.parse(e.data as string)
  } catch {
    // Not JSON: handed on as the text it is.
  }
  const ev: LiveEvent = {
    id: Number(e.lastEventId.slice(e.lastEventId.lastIndexOf('-') + 1)),
    name: e.type,
    topic: e.type.slice(0, e.type.indexOf('.')),
    data,
  }
  for (const u of [...users]) if (users.has(u) && u.names.includes(e.type)) u.on(ev)
}

function listen(names: Iterable<string>) {
  for (const n of ['ready', 'reset', ...names]) {
    if (heard.has(n)) continue
    heard.add(n)
    source!.addEventListener(n, onFrame as EventListener)
  }
}

function closeSource() {
  source?.close()
  source = null
  sourceTopics = ''
  heard = new Set()
  connected.value = false
}

/** Opens a new source for the topics in use, from the last id seen. */
function open() {
  waiting = undefined
  const { topics, names } = wanted()
  const cursor = lastId
  let needFallbackReset = hadSource && !cursor
  closeSource()
  if (topics.length === 0 || stopped) return
  hadSource = true
  const url = urlOf(topics)
  const es = new EventSource(cursor ? `${url}&last=${encodeURIComponent(cursor)}` : url)
  source = es
  sourceTopics = topics.join('&')
  listen(names)
  es.onopen = () => {
    if (es !== source) return
    connected.value = true
    failures = 0
    if (needFallbackReset) {
      needFallbackReset = false
      for (const u of [...users]) u.onReset?.()
    }
  }
  es.onerror = () => {
    if (es !== source) return
    connected.value = false
    // Still connecting: the browser reconnects by itself, with Last-Event-ID.
    if (es.readyState === CLOSED) void failed(url)
  }
}

/** The source was refused: learn why, then stop or wait and open again. */
async function failed(url: string) {
  closeSource()
  const probe = new AbortController()
  probing = probe
  let status = 0
  try {
    const res = await fetch(url, { credentials: 'same-origin', headers: { accept: 'text/event-stream' }, signal: probe.signal })
    status = res.status
  } catch {
    // The server could not be reached: wait, as for a 503.
  }
  probe.abort()
  if (probing !== probe) return
  probing = undefined
  if (status === 401 || status === 403) {
    stopped = true
    void sessionEnded()
    return
  }
  if (status === 404) {
    stopped = true
    console.warn(
      `useLive: GET ${url} answered 404; declare the topic in the app (a data.Resource's table, or events.For(app).Topic) and list live.Module() in app/modules.go with LIVE on.`,
    )
    return
  }
  waiting = setTimeout(open, BACKOFF[Math.min(failures++, BACKOFF.length - 1)])
}

/** Brings the source in line with the users: opens, reopens for new topics, listens for new names, or closes. */
function sync() {
  syncing = false
  const { topics, names } = wanted()
  if (topics.length === 0) {
    closeSource()
    clearTimeout(waiting)
    waiting = undefined
    probing?.abort()
    probing = undefined
    lastId = ''
    hadSource = false
    failures = 0
    stopped = false
    return
  }
  if (stopped || waiting || probing) return // the wait's open() takes the topics in use then
  if (source && sourceTopics === topics.join('&')) return listen(names)
  open()
}

function schedule() {
  if (syncing) return
  syncing = true
  queueMicrotask(sync)
}

/**
 * Adds a user of the page's source, outside a component: `on` gets each
 * event of `topic` (a topic, for its store's created, updated, deleted and
 * changed, or one `<topic>.<action>`), and `onReset` each reset. Returns
 * what removes it. useLive calls it on mount; DataTable through load.ts.
 */
export function subscribe(topic: string | string[], on: (e: LiveEvent) => void, opts: LiveOptions = {}): () => void {
  if (!inBrowser()) return () => {}
  const specs = (Array.isArray(topic) ? topic : [topic]).map((t) => t.trim()).filter(Boolean)
  const parsed = specs.map(parse)
  const user: User = { topics: parsed.map((p) => p.topic), names: parsed.flatMap((p) => p.names), on, onReset: opts.onReset }
  users.add(user)
  schedule()
  return () => {
    if (users.delete(user)) schedule()
  }
}

/**
 * The app's events on `topic`, from GET /api/live: a table's name (as
 * `products`) for its store's `created`, `updated`, `deleted` and `changed`,
 * or one event's full name (as `sales.recorded`), or a list of either. `on`
 * gets each as a LiveEvent; `onReset` is called when events were missed, to
 * read the data again. Call it in a component's setup: it starts listening
 * once the component has mounted and stops when it unmounts, and the page
 * shares one stream. `connected` is true while the stream is open. On the
 * server, nothing.
 */
export function useLive(topic: string | string[], on: (e: LiveEvent) => void, opts: LiveOptions = {}): { connected: Readonly<Ref<boolean>> } {
  if (inBrowser()) {
    let off: (() => void) | undefined
    onMounted(() => (off = subscribe(topic, on, opts)))
    onScopeDispose(() => off?.())
  }
  return { connected: shownConnected }
}

/**
 * A series from the events on `topic` (as useLive takes it), for a chart:
 * `pick` gives each event's value, or null to skip it, and the newest `max`
 * (default 100) are kept as `{ t, v }`, `t` being when it came, in ms since
 * the epoch.
 */
export function useLiveSeries(
  topic: string,
  pick: (e: LiveEvent) => number | null,
  opts: { max?: number } = {},
): { points: Readonly<Ref<{ t: number; v: number }[]>> } {
  const max = Math.max(1, opts.max ?? 100)
  const points = shallowRef<{ t: number; v: number }[]>([])
  useLive(topic, (e) => {
    const v = pick(e)
    if (v === null) return
    const next = [...points.value, { t: Date.now(), v }]
    points.value = next.length > max ? next.slice(next.length - max) : next
  })
  return { points }
}
