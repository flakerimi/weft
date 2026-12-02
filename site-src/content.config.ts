import type { ContentConfig } from '@weft/vite'

// The docs landing and sidebar group guides by side and order them by order.
// The skills are the repository's skills/<name>/SKILL.md, as Claude Code
// reads them: each named by `name`, with no other field than its
// description. They are served at /skills/<name>.
export default {
  docs: { schema: { side: 'string?' } },
  skills: { dir: '../skills', index: 'SKILL.md', titleField: 'name' },
} satisfies ContentConfig
