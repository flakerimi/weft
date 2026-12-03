<script setup vapor lang="ts">
// The product, as a window at the foot of the hero: the page behind the
// sign-in that the words above promise, drawn small. It is a picture (inert,
// and one sentence for a screen reader), made of text, so it is sharp at any
// size and takes the theme. Replace it with a screenshot of your product
// when there is one.
defineProps<{
  /** The product's name, at the top of the window's sidebar. */
  name: string
}>()

const nav = [
  { label: 'Orders', count: '38', current: true },
  { label: 'Customers', count: '214' },
  { label: 'Payments', count: '' },
  { label: 'Returns', count: '2' },
]
const figures = [
  { label: 'Paid today', value: '$4,820', note: '+12%', rest: 'vs yesterday', good: true },
  { label: 'To pack', value: '12', note: '4', rest: 'since noon' },
  { label: 'To ship', value: '07', note: '3 fewer', rest: 'than yesterday', good: true },
  { label: 'Waiting to be paid', value: '05', note: '$611', rest: 'outstanding' },
]
const orders = [
  { id: '1042', customer: 'Northline Cycles', total: '$262.00', state: 'Shipped', at: '15:10' },
  { id: '1041', customer: 'Brightside Books', total: '$299.00', state: 'Packed', at: '14:02' },
  { id: '1040', customer: 'Harbor & Co', total: '$151.00', state: 'Waiting', at: '13:40' },
  { id: '1039', customer: 'Juniper Tea', total: '$77.00', state: 'Paid', at: '13:12' },
  { id: '1038', customer: 'Atlas Print', total: '$418.00', state: 'Paid', at: '12:57' },
]
</script>

<template>
  <figure class="peek">
    <div class="peek__window" inert aria-hidden="true">
      <div class="peek__bar"><i /><i /><i /></div>
      <div class="peek__app">
        <div class="peek__side">
          <p class="peek__brand">{{ name }}</p>
          <p class="peek__search"><span>Search</span><b>⌘</b><b>K</b></p>
          <ul>
            <li v-for="item in nav" :key="item.label" :data-current="item.current ? '' : undefined">
              <span>{{ item.label }}</span>
              <span class="peek__count">{{ item.count }}</span>
            </li>
          </ul>
        </div>
        <div class="peek__main">
          <p class="peek__title">Today <span>3 December</span></p>
          <dl class="peek__figures">
            <div v-for="figure in figures" :key="figure.label">
              <dt>{{ figure.label }}</dt>
              <dd>{{ figure.value }}</dd>
              <dd class="peek__note"><b :data-good="figure.good ? '' : undefined">{{ figure.note }}</b> {{ figure.rest }}</dd>
            </div>
          </dl>
          <div class="peek__orders">
            <div v-for="order in orders" :key="order.id">
              <span class="peek__id">{{ order.id }}</span>
              <span class="peek__who">{{ order.customer }}</span>
              <span class="peek__state" :data-state="order.state"><i />{{ order.state }}</span>
              <span class="peek__at">{{ order.at }}</span>
              <span class="peek__total">{{ order.total }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
    <figcaption class="weft-visually-hidden">A picture of the product: today's orders, with what was paid, what is to pack and to ship, and the newest orders with their states.</figcaption>
  </figure>
</template>

<style>
/* The window: the app's own two surfaces, a hairline between them, and
   type two sizes smaller than the page's. Only --weft-* tokens, each with a
   fallback. */
.peek {
  margin: 0;
  text-align: start;
  font-size: 0.8125rem;
  line-height: 1.35;
}
.peek__window {
  --peek-line: var(--weft-border-width, 1px) solid var(--weft-color-border, #27272a);
  --peek-mono: var(--weft-font-mono, ui-monospace, monospace);
  --peek-muted: var(--weft-color-text-muted, #a1a1aa);
  overflow: hidden;
  color: var(--weft-color-text, #fafafa);
  background: var(--weft-color-surface, #18181b);
  border: var(--peek-line);
  border-radius: var(--weft-radius-card, 12px) var(--weft-radius-card, 12px) 0 0;
  border-block-end: 0;
  box-shadow: 0 -1px 0 0 color-mix(in srgb, var(--weft-color-text, #fafafa) 6%, transparent) inset;
}
.peek p,
.peek ul,
.peek dl,
.peek dd { margin: 0; padding: 0; }
.peek__bar { display: flex; gap: 6px; padding: 10px 12px; border-block-end: var(--peek-line); }
.peek__bar i { inline-size: 9px; block-size: 9px; border-radius: 50%; background: color-mix(in srgb, var(--weft-color-text, #fafafa) 16%, transparent); }
.peek__app { display: grid; grid-template-columns: 13rem minmax(0, 1fr); }
.peek__side { display: grid; align-content: start; gap: 0.75rem; padding: 1rem 0.75rem; border-inline-end: var(--peek-line); background: var(--weft-color-bg, #09090b); }
.peek__brand { padding-inline: 0.5rem; font-weight: 600; font-size: 0.9375rem; }
.peek__search {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0.4rem 0.5rem;
  color: var(--peek-muted);
  background: var(--weft-color-surface, #18181b);
  border: var(--peek-line);
  border-radius: var(--weft-radius-control, 8px);
}
.peek__search span { flex: 1; }
.peek__search b {
  min-inline-size: 1.25rem;
  padding: 0 0.25rem;
  text-align: center;
  font: 0.6875rem / 1.6 var(--peek-mono);
  color: var(--peek-muted);
  border: var(--peek-line);
  border-radius: 4px;
}
.peek__side ul { display: grid; gap: 2px; list-style: none; }
.peek__side li { display: flex; justify-content: space-between; padding: 0.4rem 0.5rem; color: var(--peek-muted); border-radius: var(--weft-radius-control, 8px); }
.peek__side li[data-current] { color: var(--weft-color-text, #fafafa); background: var(--weft-color-surface, #18181b); box-shadow: 0 0 0 var(--weft-border-width, 1px) var(--weft-color-border, #27272a); }
.peek__count,
.peek__note,
.peek__id,
.peek__at { font-family: var(--peek-mono); font-size: 0.75rem; color: var(--peek-muted); }
.peek__main { display: grid; align-content: start; gap: 1rem; padding: 1.25rem 1.5rem 0; min-inline-size: 0; }
.peek__title { font-size: 1.5rem; font-weight: 500; letter-spacing: -0.02em; }
.peek__title span { color: var(--peek-muted); }
.peek__figures { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 0.75rem; }
.peek__figures > div { display: grid; gap: 2px; padding: 0.75rem 0.875rem; background: var(--weft-color-bg, #09090b); border: var(--peek-line); border-radius: var(--weft-radius-control, 8px); }
.peek__figures dt { color: var(--peek-muted); }
.peek__figures dd:not(.peek__note) { font-size: 1.375rem; font-weight: 600; letter-spacing: -0.02em; }
.peek__note b { font-weight: 500; color: var(--weft-color-text, #fafafa); }
.peek__note b[data-good] { color: var(--weft-color-success-text, #2dc866); }
.peek__orders { display: grid; border: var(--peek-line); border-block-end: 0; border-radius: var(--weft-radius-control, 8px) var(--weft-radius-control, 8px) 0 0; }
.peek__orders > div {
  display: grid;
  grid-template-columns: 3.5rem minmax(0, 1fr) 6.5rem 3.5rem 5.5rem;
  align-items: center;
  gap: 0.75rem;
  padding: 0.55rem 0.875rem;
  border-block-end: var(--peek-line);
}
.peek__who { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.peek__total { text-align: end; font-variant-numeric: tabular-nums; }
/* A state is a dot and a word: the dot carries the colour. */
.peek__state { display: inline-flex; align-items: center; gap: 0.4rem; color: var(--peek-muted); }
.peek__state i { inline-size: 7px; block-size: 7px; border-radius: 50%; background: var(--peek-muted); }
.peek__state[data-state="Paid"] i { background: var(--weft-color-success, #22c55e); }
.peek__state[data-state="Packed"] i { background: var(--weft-color-warning, #f59e0b); }
.peek__state[data-state="Shipped"] i { background: var(--weft-color-primary, #3b82f6); }

/* Narrow: the window keeps its figures and its list, and loses its sidebar. */
@media (max-width: 719.98px) {
  .peek__app { grid-template-columns: minmax(0, 1fr); }
  .peek__side { display: none; }
  .peek__main { padding: 1rem 1rem 0; }
  .peek__figures { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .peek__orders > div { grid-template-columns: minmax(0, 1fr) 5.5rem 4.5rem; }
  .peek__id,
  .peek__at { display: none; }
}
</style>
