/**
 * useTableData(options)
 *
 * A Table's rows: from `rows()`, sorted (stably) and sliced to the page on
 * the client; or from `fetch()`, asked for the page in the wire format
 * (`{ page, per_page, sort, q, filter }`, each of the last three absent
 * when none) whenever one of those values changes while `active()` (the
 * Table passes "mounted", so the server and the first render draw a busy
 * table and agree). Only the answer to the latest question is kept; a
 * rejection is kept in `failed` and passed to `onError`. `load()` asks
 * again.
 *
 * Each row comes with its key: `rowKey()` (a property name or a function),
 * else its `id`, else its place (in `rows`, or `<page>:<index>` for a
 * fetched row, which is not stable across pages and sorts: with
 * `needKeys()` true, as when rows can be chosen, a fetched row without a
 * key of its own warns once in development).
 *
 * `perPage` resolves to the option, or 20 with `fetch`; `currentPage` keeps
 * the page inside the pages there are (on the client; with fetch the
 * server's total is not known before the answer). When the latest answer
 * has no rows and a total whose last page is before the page asked (the
 * last row of the last page was deleted, or the rows shrank by more), the
 * page is moved to that last page through `setPage`, which asks once more;
 * an answer for a page that is the last, or one that is stale, moves
 * nothing, so a server that keeps answering empty cannot make it loop. If
 * the parent does not take the move (it binds the page one-way and keeps
 * it), the page it keeps is not asked again with the same query: it is
 * shown empty. Any other page, query or `load()` asks.
 * `busy` is `loading()`, or a fetch under way, or no answer yet; a quiet
 * `load({ quiet: true })` (a live table reading again) is not busy, so the
 * rows shown stay as they are until the answer replaces them.
 */
import { computed, nextTick, onScopeDispose, ref, shallowRef, watch, type ComputedRef, type Ref, type ShallowRef } from 'vue'
import { activeFilters, keyOf, sortRows, valueOf, type RowKey, type TableColumn, type TableFetch, type TableQuery } from './table.ts'

export interface TableDataOptions<T> {
  rows: () => T[] | undefined
  fetch: () => TableFetch<T> | undefined
  columns: () => TableColumn<T>[]
  rowKey: () => string | ((row: T) => RowKey) | undefined
  sort: Readonly<Ref<string | null>>
  page: Readonly<Ref<number>>
  perPage: () => number | undefined
  /** The search text sent as `q`. */
  search?: () => string | undefined
  /** Milliseconds to wait before asking `fetch` after a non-empty `search` change; default 250. */
  searchDebounce?: () => number | undefined
  /** The filters sent as `filter[key]=value`. */
  filters?: () => Record<string, string> | undefined
  loading: () => boolean
  active: () => boolean
  /** Rows can be chosen, so they need keys of their own. */
  needKeys?: () => boolean
  /** The locale text sorts in (a WeftProvider's); default en-US. */
  locale?: () => string
  onError?: (error: unknown) => void
  /** Moves to another page, as choosing it in the Pagination does. */
  setPage?: (page: number) => void
}

export interface TableEntry<T> {
  row: T
  key: RowKey
}

export interface TableData<T> {
  /** The rows shown, with their keys. */
  shown: ComputedRef<TableEntry<T>[]>
  total: ComputedRef<number>
  perPage: ComputedRef<number | undefined>
  pageCount: ComputedRef<number>
  currentPage: ComputedRef<number>
  busy: ComputedRef<boolean>
  failed: ShallowRef<unknown>
  load: (opts?: { quiet?: boolean }) => Promise<void>
}

let warnedKeys = false

export function useTableData<T>(opts: TableDataOptions<T>): TableData<T> {
  const remote = shallowRef<{ items: T[]; total: number } | null>(null)
  const fetching = ref(false)
  const failed = shallowRef<unknown>(null)
  const perPage = computed(() => opts.perPage() ?? (opts.fetch() ? 20 : undefined))

  let asked = 0
  let inflight: Promise<void> | null = null
  let searchTimer: ReturnType<typeof setTimeout> | null = null
  function clearSearchTimer() {
    if (searchTimer !== null) {
      clearTimeout(searchTimer)
      searchTimer = null
    }
  }
  onScopeDispose(clearSearchTimer)
  // A move to the last page the parent has not taken: the page answered as
  // past the end, the total and the rest of the query, so that the same
  // question is not asked again.
  let moved: { from: number; total: number; rest: string } | null = null
  function ask(quiet = false): Promise<void> {
    const p = runAsk(quiet)
    inflight = p
    return p
  }
  async function runAsk(quiet: boolean): Promise<void> {
    clearSearchTimer()
    const fetch = opts.fetch()
    if (!fetch) return
    const mine = ++asked
    failed.value = null
    const q = opts.search?.()
    const filters = activeFilters(opts.filters?.())
    const query: TableQuery = {
      page: opts.page.value,
      per_page: perPage.value!,
      ...(opts.sort.value ? { sort: opts.sort.value } : {}),
      ...(q ? { q } : {}),
      ...(filters ? { filter: filters } : {}),
    }
    const rest = JSON.stringify({ ...query, page: undefined })
    if (moved?.rest !== rest) moved = null
    if (moved && query.page === moved.from) {
      // The parent kept a page past the last: show it empty, ask nothing.
      remote.value = { items: [], total: moved.total }
      moved = null
      fetching.value = false
      return
    }
    // A question asked before this one may still be under way; a quiet one leaves its busy state as it is.
    fetching.value = quiet ? fetching.value : true
    try {
      const answer = await fetch(query)
      if (mine !== asked) return
      const last = Math.max(1, Math.ceil(answer.total / Math.max(1, query.per_page)))
      if (answer.items.length === 0 && answer.total > 0 && query.page > last && opts.setPage) {
        const prevInflight = inflight
        const kept = (moved = { from: query.page, total: answer.total, rest })
        opts.setPage(last) // the watcher asks for it, once
        // A parent that took the move has the page by the next tick; one that
        // keeps its own has put it back by then.
        await nextTick()
        if (moved === kept && opts.page.value === last) moved = null
        if (mine !== asked && inflight && inflight !== prevInflight) await inflight
        return
      }
      if (moved?.total !== answer.total) moved = null
      remote.value = { items: answer.items, total: answer.total }
    } catch (error) {
      if (mine !== asked) return
      failed.value = error
      opts.onError?.(error)
    } finally {
      if (mine === asked) fetching.value = false
    }
  }
  /** Asks again, whatever was learned of the last page; quietly, without the busy state, with `quiet`. */
  function load(opts: { quiet?: boolean } = {}) {
    moved = null
    return ask(opts.quiet)
  }
  // Primitive sources: asking again only when a value of the query changes.
  watch(
    [opts.active, () => opts.page.value, () => perPage.value, () => opts.sort.value, () => opts.search?.(), () => JSON.stringify(activeFilters(opts.filters?.()) ?? {}), opts.fetch],
    ([on, p, pp, s, q, f, fn], prev) => {
      if (!on) return
      clearSearchTimer()
      const delay = opts.searchDebounce?.() ?? 250
      const wasOn = prev?.[0]
      const searchChanged = wasOn && q !== prev?.[4]
      const nonSearchChanged =
        !wasOn ||
        (p !== prev?.[1] && !(searchChanged && p === 1)) ||
        pp !== prev?.[2] ||
        s !== prev?.[3] ||
        f !== prev?.[5]
      // Note: fn !== prev?.[6] is intentionally omitted from nonSearchChanged
      // when searchChanged is true, because in Vue Vapor a parent template with
      // `:fetch="(q) => list(q)"` re-evaluates every prop getter in a single
      // RenderEffect whenever `:search` changes, giving `fetch` a fresh closure
      // on every keystroke. When `fetch` changes on its own (`!searchChanged`),
      // `void ask()` runs immediately below.
      void fn
      if (searchChanged && !nonSearchChanged && q && delay > 0) {
        asked++
        searchTimer = setTimeout(() => {
          searchTimer = null
          void ask()
        }, delay)
        return
      }
      void ask()
    },
    { immediate: true },
  )

  const total = computed(() => (opts.fetch() ? (remote.value?.total ?? 0) : (opts.rows()?.length ?? 0)))
  const pageCount = computed(() => (perPage.value ? Math.ceil(total.value / Math.max(1, perPage.value)) : 1))
  const currentPage = computed(() =>
    opts.fetch() ? opts.page.value : Math.min(Math.max(1, opts.page.value), Math.max(1, pageCount.value)),
  )

  const shown = computed<TableEntry<T>[]>(() => {
    const rowKey = opts.rowKey()
    if (opts.fetch()) {
      const p = currentPage.value
      return (remote.value?.items ?? []).map((row, i) => {
        const fallback = `${p}:${i}`
        const key = keyOf(row, rowKey, fallback)
        if (key === fallback && opts.needKeys?.()) warnKeyless()
        return { row, key }
      })
    }
    const entries = (opts.rows() ?? []).map((row, i) => ({ row, key: keyOf(row, rowKey, i) }))
    const byEntry: TableColumn<TableEntry<T>>[] = opts.columns().map((c) => ({ key: c.key, accessor: (e) => valueOf(c, e.row) }))
    const sorted = sortRows(entries, byEntry, opts.sort.value, opts.locale?.())
    if (!perPage.value) return sorted
    const start = (currentPage.value - 1) * perPage.value
    return sorted.slice(start, start + perPage.value)
  })

  const busy = computed(() => opts.loading() || (!!opts.fetch() && (fetching.value || (!remote.value && !failed.value))))

  return { shown, total, perPage, pageCount, currentPage, busy, failed, load }
}

function warnKeyless() {
  if (!import.meta.env.DEV || warnedKeys) return
  warnedKeys = true
  console.warn(
    'Table: rows from fetch need a key of their own to be chosen; give each an `id`, or set `rowKey`, so v-model:selected keeps its rows across pages and sorts.',
  )
}
