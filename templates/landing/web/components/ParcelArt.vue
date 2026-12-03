<script setup vapor lang="ts">
// The picture in the hero: one order on its way, drawn in halftone, with what
// happened to it tagged where it happened. It is an SVG drawn with the
// theme's tokens, so it takes any theme; the tags' colours are the ones the
// product gives an order's states. Change the tags' words in `tags`; the
// drawing is yours to replace with a picture of what you make.
//
// A tag is as wide as its text: a letter of the mono face is 0.6 of its
// size, and textLength holds the text to that, whatever mono face is used.
const LETTER = 6.6
const tags = [
  { text: 'Placed 13:40', tone: 'quiet', x: 22, y: 396, from: [97.5, 443], to: [78, 416] },
  { text: 'Order 1042', tone: 'quiet', x: 30, y: 292, from: [182, 242], to: [110, 302] },
  { text: 'Paid $262', tone: 'paid', x: 424, y: 318, from: [372.8, 256], to: [432, 328] },
  { text: 'Packed 14:02', tone: 'packed', x: 196, y: 28, from: [300, 146], to: [256, 48] },
  { text: 'Shipped 15:10', tone: 'shipped', x: 430, y: 170, from: [478.5, 223], to: [470, 190] },
].map((tag, i) => ({ ...tag, i, width: tag.text.length * LETTER + 16, length: tag.text.length * LETTER }))
</script>

<template>
  <svg class="art" viewBox="0 0 560 480" role="img" aria-label="A parcel on its way: the order placed at 13:40, paid, packed at 14:02 and shipped at 15:10">
    <defs>
        <!-- Halftone: light as dots on each face's own grid, larger where more of it falls. -->
      <pattern id="art-dots-top" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="matrix(0.866 -0.5 -0.866 -0.5 262 236)">
        <circle cx="2.5" cy="2.5" r="1.75" />
      </pattern>
      <pattern id="art-dots-left" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="matrix(-0.866 -0.5 0 1 262 236)">
        <circle cx="2.5" cy="2.5" r="1.15" />
      </pattern>
      <pattern id="art-dots-right" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="matrix(0.866 -0.5 0 1 262 236)">
        <circle cx="2.5" cy="2.5" r="0.62" />
      </pattern>
      <pattern id="art-dots-ground" width="9" height="9" patternUnits="userSpaceOnUse" patternTransform="matrix(0.866 -0.5 -0.866 -0.5 262 348)">
        <circle cx="4.5" cy="4.5" r="0.8" />
      </pattern>
      <radialGradient id="art-fade" cx="279" cy="273" r="250" gradientUnits="userSpaceOnUse">
        <stop offset="0.25" stop-color="white" stop-opacity="0.9" />
        <stop offset="1" stop-color="white" stop-opacity="0" />
      </radialGradient>
      <mask id="art-ground">
        <polygon points="32.5,292 246.4,415.5 526.1,254 312.2,130.5" fill="url(#art-fade)" />
      </mask>
    </defs>

    <!-- The ground it stands on, fading out. -->
    <polygon class="art__ground" points="32.5,292 246.4,415.5 526.1,254 312.2,130.5" fill="url(#art-dots-ground)" mask="url(#art-ground)" />

    <!-- The way it goes: in from the left, out to the right, a stop where something happened. -->
    <g class="art__route">
      <path d="M67.2 460.5 L246.4 357" />
      <path d="M424.8 254 L530 193.3" />
      <circle cx="97.5" cy="443" r="3.5" />
      <circle cx="179.7" cy="395.5" r="3.5" />
      <circle cx="478.5" cy="223" r="3.5" />
    </g>


    <!-- The parcel: top, left and right, each a flat tone under its dots. -->
    <g class="art__box">
      <polygon class="art__face art__face--top" points="262,236 409.2,151 296.6,86 149.4,171" />
      <polygon class="art__dots" points="262,236 409.2,151 296.6,86 149.4,171" fill="url(#art-dots-top)" />
      <polygon class="art__face art__face--left" points="262,236 149.4,171 149.4,283 262,348" />
      <polygon class="art__dots" points="262,236 149.4,171 149.4,283 262,348" fill="url(#art-dots-left)" />
      <polygon class="art__face art__face--right" points="262,236 409.2,151 409.2,263 262,348" />
      <polygon class="art__dots" points="262,236 409.2,151 409.2,263 262,348" fill="url(#art-dots-right)" />
      <!-- The tape, over the top and down the near side. -->
      <polygon class="art__tape" points="214.4,208.5 197,198.5 344.2,113.5 361.6,123.5" />
      <polygon class="art__tape art__tape--side" points="214.4,208.5 197,198.5 197,236.5 214.4,246.5" />
      <!-- The label: an address in three lines, and its bars. -->
      <polygon class="art__label" points="303.6,238 372.8,198 372.8,256 303.6,296" />
      <path class="art__ink" d="M312.2 245 L359 218 M312.2 254 L348.6 233 M312.2 263 L341.7 246" />
      <path
        class="art__ink art__ink--bars"
        d="M312.2 271v14 M315.7 269v14 M319.2 267v14 M324.4 264v14 M326.9 262.5v14 M332.1 259.5v14 M334.7 258v14 M339.9 255v14 M345.1 252v14 M347.7 250.5v14 M352.9 247.5v14 M358.1 244.5v14 M360.7 243v14 M365.9 240v14"
      />
      <path class="art__edge" d="M262 236 L409.2 151 L296.6 86 L149.4 171 Z M262 236 V348 M149.4 171 V283 L262 348 L409.2 263 V151" />
    </g>

    <!-- What happened, where it happened. -->
    <g v-for="tag in tags" :key="tag.text" class="art__tag" :data-tone="tag.tone" :style="{ '--i': tag.i }">
      <path class="art__lead" :d="`M${tag.from[0]} ${tag.from[1]} L${tag.to[0]} ${tag.to[1]}`" />
      <circle class="art__pin" :cx="tag.from[0]" :cy="tag.from[1]" r="2.75" />
      <rect class="art__plate" :x="tag.x" :y="tag.y" :width="tag.width" height="22" rx="5" />
      <text class="art__word" :x="tag.x + 8" :y="tag.y + 15" :textLength="tag.length" lengthAdjust="spacingAndGlyphs">{{ tag.text }}</text>
    </g>
  </svg>
</template>

<style>
/* The picture's colours are the theme's. Light is drawn as dots: most on
   the top, fewer on the near side, fewest on the far side. Only --weft-* tokens,
   each with a fallback. */
.art {
  display: block;
  inline-size: 100%;
  block-size: auto;
  overflow: visible;
  --art-ink: var(--weft-color-text, #fafafa);
  --art-paper: var(--weft-color-surface, #18181b);
}
.art__face--top { fill: color-mix(in srgb, var(--art-ink) 12%, var(--art-paper)); }
.art__face--left { fill: color-mix(in srgb, var(--art-ink) 7%, var(--art-paper)); }
.art__face--right { fill: color-mix(in srgb, var(--art-ink) 3%, var(--art-paper)); }
.art__dots { opacity: 0.85; }
.art pattern circle { fill: var(--art-ink); }
.art__edge {
  fill: none;
  stroke: color-mix(in srgb, var(--art-ink) 62%, transparent);
  stroke-width: 1.25;
  stroke-linejoin: round;
}
.art__tape { fill: color-mix(in srgb, var(--weft-color-warning, #f59e0b) 62%, var(--art-paper)); }
.art__tape--side { fill: color-mix(in srgb, var(--weft-color-warning, #f59e0b) 44%, var(--art-paper)); }
.art__label { fill: color-mix(in srgb, var(--art-ink) 92%, var(--art-paper)); }
.art__ink { fill: none; stroke: var(--art-paper); stroke-width: 2.2; stroke-linecap: round; }
.art__ink--bars { stroke-width: 1.6; stroke-linecap: butt; }
.art__ground { opacity: 0.4; }
.art__route { fill: var(--art-paper); stroke: color-mix(in srgb, var(--art-ink) 40%, transparent); stroke-width: 1.25; }
.art__route path { fill: none; stroke-dasharray: 2 7; stroke-linecap: round; stroke-width: 2; }

/* A tag: a plate in the colour of the state it names, a line to where it
   happened, a pin there. The quiet ones are facts, not states. */
.art__tag { --tag: var(--art-ink); --tag-word: var(--weft-color-bg, #09090b); }
.art__tag[data-tone="paid"] { --tag: var(--weft-color-success, #22c55e); --tag-word: var(--weft-color-success-fg, #18181b); }
.art__tag[data-tone="packed"] { --tag: var(--weft-color-warning, #f59e0b); --tag-word: var(--weft-color-warning-fg, #18181b); }
.art__tag[data-tone="shipped"] { --tag: var(--weft-color-primary, #3b82f6); --tag-word: var(--weft-color-primary-fg, #18181b); }
.art__plate { fill: var(--tag); }
.art__lead { fill: none; stroke: var(--tag); stroke-width: 1; }
.art__pin { fill: var(--tag); stroke: var(--art-paper); stroke-width: 1.5; }
.art__word {
  fill: var(--tag-word);
  font-family: var(--weft-font-mono, ui-monospace, monospace);
  font-size: 11px;
  font-weight: 600;
}
.art__tag[data-tone="quiet"] { --tag: color-mix(in srgb, var(--art-ink) 46%, transparent); }
.art__tag[data-tone="quiet"] .art__plate { fill: var(--art-paper); stroke: color-mix(in srgb, var(--art-ink) 30%, transparent); stroke-width: 1; }
.art__tag[data-tone="quiet"] .art__word { fill: color-mix(in srgb, var(--art-ink) 78%, transparent); font-weight: 500; }

/* The tags arrive in the order it happened, once. */
.art__tag { animation: art-arrive 0.5s cubic-bezier(0.2, 0.7, 0.2, 1) both; animation-delay: calc(var(--i) * 110ms + 250ms); }
@keyframes art-arrive {
  from { opacity: 0; transform: translateY(6px); }
  to { opacity: 1; transform: none; }
}
@media (prefers-reduced-motion: reduce) {
  .art__tag { animation: none; }
}
</style>
