// The file upload control EntityDialog draws for a field the schema says is
// an image or a file (`format: 'image' | 'file'`). A page pays for FileUpload
// and Progress, their CSS included, only when it imports useFileFields, since
// a page's CSS is all it can reach; without it EntityDialog draws a plain
// read-only line with the file's name and warns once in dev.
import { provide } from 'vue'
import FileUpload from '../forms/FileUpload.vue'
import { fileFieldsKey } from './entity.ts'

/**
 * Gives every EntityDialog this component draws, a DataTable's among them,
 * the FileUpload control for its image and file fields. Call it in the setup
 * of the island that draws them.
 */
export function useFileFields(): void {
  provide(fileFieldsKey, { FileUpload })
}
