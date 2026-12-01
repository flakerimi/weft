// Each rule, with what it lets through and what it reports, word for word:
// the message is what an agent reads, so it names the component or function
// to use instead.
import plugin from '../src/index.js'
import { page, tester, ts, vue } from './tester.js'

const t = tester()
const raw = (/** @type {string} */ el, /** @type {string} */ component) => `<${el}> is a raw control; use Weft's ${component} (weft catalog ${component}).`

t.run('weft/no-raw-control', plugin.rules['no-raw-control'], {
  valid: [
    vue('<template><Button>Save</Button></template>'),
    // Nothing of Weft's takes a hidden input's place, in any case.
    vue('<template><input type="hidden" name="next" value="/"></template>'),
    vue('<template><input type="HIDDEN" name="next" value="/"></template>'),
    // A component named like an Object.prototype method is not a raw control.
    vue('<template><toString /><constructor /></template>'),
    // Text and comments are not elements.
    vue('<template><p>Write &lt;button&gt; never.</p><!-- <button>x</button> --></template>'),
    vue('<script setup vapor lang="ts">const tag = "<button>"</script><template><p>{{ tag }}</p></template>'),
    // A component of the app's own may be named anything else.
    vue('<template><SaveButton /><my-select /></template>'),
    // A file with no template has none to look at.
    ts('export const button = "<button>"'),
  ],
  invalid: [
    { ...vue('<template><button @click="save">Save</button></template>'), errors: [{ message: raw('button', 'Button'), line: 1, column: 11 }] },
    { ...vue('<template><select v-model="v"><option>a</option></select></template>'), errors: [{ message: raw('select', 'Select') }] },
    { ...vue('<template><textarea v-model="v" /></template>'), errors: [{ message: raw('textarea', 'Textarea') }] },
    { ...vue('<template><dialog open>Hi</dialog></template>'), errors: [{ message: raw('dialog', 'Dialog') }] },
    { ...vue('<template><input v-model="v"></template>'), errors: [{ message: raw('input', 'Input') }] },
    { ...vue('<template><input type="text" v-model="v"></template>'), errors: [{ message: raw('input', 'Input') }] },
    { ...vue('<template><input type="checkbox" v-model="on"></template>'), errors: [{ message: raw('input', 'Checkbox') }] },
    { ...vue('<template><input type="CHECKBOX" v-model="on"></template>'), errors: [{ message: raw('input', 'Checkbox') }] },
    { ...vue('<template><input type="toString"></template>'), errors: [{ message: raw('input', 'Input') }] },
    { ...vue('<template><input type="radio" name="a"></template>'), errors: [{ message: raw('input', 'RadioGroup') }] },
    { ...vue('<template><input type="number"></template>'), errors: [{ message: raw('input', 'InputNumber') }] },
    { ...vue('<template><input type="file"></template>'), errors: [{ message: raw('input', 'FileUpload') }] },
    { ...vue('<template><input type="range"></template>'), errors: [{ message: raw('input', 'Slider') }] },
    { ...vue('<template><input type="date"></template>'), errors: [{ message: raw('input', 'DatePicker') }] },
    { ...vue('<template><input type="time"></template>'), errors: [{ message: raw('input', 'InputTime') }] },
    // A type that is bound is not known: Input, which takes a type.
    { ...vue('<template><input :type="kind"></template>'), errors: [{ message: raw('input', 'Input') }] },
    // In a slot of a Weft component it is still a raw control.
    { ...vue('<template><Popover><template #trigger><button>Open</button></template></Popover></template>'), errors: [{ message: raw('button', 'Button') }] },
    // Each one is reported, where it is.
    {
      ...vue('<template>\n  <form>\n    <input name="q">\n    <button>Go</button>\n  </form>\n</template>'),
      errors: [
        { message: raw('input', 'Input'), line: 3, column: 5 },
        { message: raw('button', 'Button'), line: 4, column: 5 },
      ],
    },
  ],
})

const library = (/** @type {string} */ source) => `${source} is another UI library; use Weft's components (weft catalog).`

t.run('weft/no-ui-library', plugin.rules['no-ui-library'], {
  valid: [
    ts("import { Button } from '@weft/ui'"),
    ts("import { ref } from 'vue'"),
    // A name that only begins like one is another package.
    ts("import x from 'vant-utils'"),
    ts("import x from './quasar'"),
    ts("import x from 'my-element-plus-theme'"),
  ],
  invalid: [
    { ...ts("import { ElButton } from 'element-plus'"), errors: [{ message: library('element-plus') }] },
    { ...ts("import Button from 'primevue/button'"), errors: [{ message: library('primevue/button') }] },
    { ...ts("import { Dialog } from '@headlessui/vue'"), errors: [{ message: library('@headlessui/vue') }] },
    { ...ts("import 'vuetify/styles'"), errors: [{ message: library('vuetify/styles') }] },
    { ...ts("const m = await import('naive-ui')"), errors: [{ message: library('naive-ui') }] },
    { ...ts("export { NButton } from 'naive-ui'"), errors: [{ message: library('naive-ui') }] },
    { ...vue("<script setup vapor lang=\"ts\">import { QBtn } from 'quasar'</script><template><QBtn /></template>"), errors: [{ message: library('quasar') }] },
  ],
})

const device = 'Do not check the device; use useWeft() for input and surface, and useWidth() for width.'

t.run('weft/no-device-check', plugin.rules['no-device-check'], {
  valid: [
    ts("import { useWeft } from '@weft/ui'\nconst weft = useWeft()"),
    ts('const language = navigator.language'),
    // A property of the app's own is not the browser's.
    ts('const agent = request.userAgent'),
    ts('const isMobileMenuOpen = false'),
  ],
  invalid: [
    { ...ts('const ua = navigator.userAgent'), errors: [{ message: device }] },
    { ...ts('if (/iPhone/.test(window.navigator.userAgent)) go()'), errors: [{ message: device }] },
    { ...ts('const mac = navigator.platform.startsWith("Mac")'), errors: [{ message: device }] },
    { ...ts('const touch = navigator.maxTouchPoints > 0'), errors: [{ message: device }] },
    { ...ts('const isMobile = innerWidth < 768'), errors: [{ message: device }] },
    { ...ts('function isTablet() { return false }'), errors: [{ message: device }] },
    { ...ts('const { isIOS } = flags'), errors: [{ message: device }] },
    { ...vue('<script setup vapor lang="ts">const isAndroid = false</script><template><p /></template>'), errors: [{ message: device }] },
  ],
})

const vapor = (/** @type {string} */ what) => `${what} is not Vapor; write <script setup vapor lang="ts">.`

t.run('weft/vapor-only', plugin.rules['vapor-only'], {
  valid: [
    vue('<script setup vapor lang="ts">const a = 1</script><template><p>{{ a }}</p></template>'),
    vue('<template><p>No script at all.</p></template>'),
    // A .ts file is not a component.
    ts("import { ref, computed } from 'vue'\nexport default { name: 'not-a-component' }"),
  ],
  invalid: [
    { ...vue('<script setup lang="ts">const a = 1</script><template><p>{{ a }}</p></template>'), errors: [{ message: vapor('<script setup> without vapor') }] },
    { ...vue('<script lang="ts">export default { data: () => ({ a: 1 }) }</script><template><p>{{ a }}</p></template>'), errors: [{ message: vapor('A component written with export default') }] },
    { ...vue("<script setup vapor lang=\"ts\">import { getCurrentInstance } from 'vue'</script><template><p /></template>"), errors: [{ message: vapor('getCurrentInstance') }] },
    { ...ts("import { h, ref } from 'vue'"), errors: [{ message: vapor('h') }] },
    { ...ts("import { defineComponent } from 'vue'"), errors: [{ message: vapor('defineComponent') }] },
  ],
})

const fetched = (/** @type {string} */ path) => `Call the server through api from web/.weft-types/api.ts, not fetch('${path}').`

t.run('weft/no-api-fetch', plugin.rules['no-api-fetch'], {
  valid: [
    ts("import { api } from './.weft-types/api'\nconst list = await api.products.list()"),
    ts("const res = await fetch('https://example.com/data.json')"),
    ts("const res = await fetch('/content/posts.json')"),
    // Only a path that is /api, or under it, and only the browser's fetch.
    ts("const res = await fetch('/apiary')"),
    ts('const res = await fetch(url)'),
    ts("const res = await client.fetch('/api/products')"),
  ],
  invalid: [
    { ...ts("const res = await fetch('/api/products')"), errors: [{ message: fetched('/api/products') }] },
    { ...ts('const res = await fetch(`/api/products/${id}`)'), errors: [{ message: fetched('/api/products/…') }] },
    { ...ts("const res = await window.fetch('/api')"), errors: [{ message: fetched('/api') }] },
    { ...ts("const res = await globalThis.fetch('/api/items')"), errors: [{ message: fetched('/api/items') }] },
    { ...ts("const res = await fetch('/api/auth/me', { credentials: 'include' })"), errors: [{ message: fetched('/api/auth/me') }] },
    { ...vue("<script setup vapor lang=\"ts\">const r = fetch('/api/x?y=1')</script><template><p /></template>"), errors: [{ message: fetched('/api/x?y=1') }] },
  ],
})

const classes = (/** @type {number} */ count) => `${count} classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own.`

t.run('weft/class-list', plugin.rules['class-list'], {
  valid: [
    page('<template><div class="a b c d e f g h">eight</div></template>'),
    // A bound class is the app's own business.
    page('<template><div :class="[a, b, c, d, e, f, g, h, i]">bound</div></template>'),
    // Only pages: a component of the app's may be as long as it likes.
    vue('<template><div class="a b c d e f g h i j">ten</div></template>'),
  ],
  invalid: [
    { ...page('<template><div class="a b c d e f g h i">nine</div></template>'), errors: [{ message: classes(9) }] },
    { code: '<template><div class="a b c d e f g h i">nine</div></template>', filename: 'web/pages/index.vue', errors: [{ message: classes(9) }] },
    { ...page('<template><div class="  a b c\n d e f g h i j  ">ten</div></template>'), errors: [{ message: classes(10) }] },
  ],
})
