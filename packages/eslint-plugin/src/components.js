// The raw controls Weft has a component for, by the element written, and for
// <input> by its type. test/index.test.js holds every name here to the
// catalogue, so a message never names a component that is not there.

export const RAW = {
  /** @type {Record<string, string>} */
  byElement: {
    button: 'Button',
    select: 'Select',
    textarea: 'Textarea',
    dialog: 'Dialog',
  },
  /** @type {Record<string, string>} */
  byInputType: {
    checkbox: 'Checkbox',
    radio: 'RadioGroup',
    number: 'InputNumber',
    file: 'FileUpload',
    range: 'Slider',
    date: 'DatePicker',
    time: 'InputTime',
  },
  /** An <input> of any other type, or of a type that is bound: Input takes a type. */
  input: 'Input',
}

/** Other UI libraries: an import of one, or of a path under one, is reported. */
export const UI_LIBRARIES = [
  'element-plus',
  'vuetify',
  'primevue',
  'naive-ui',
  'ant-design-vue',
  'quasar',
  '@nuxt/ui',
  '@headlessui/vue',
  'radix-vue',
  'reka-ui',
  '@ark-ui/vue',
  'bootstrap-vue-next',
  'flowbite-vue',
  '@chakra-ui/vue',
  'vant',
  'daisyui',
  'shadcn-vue',
]
