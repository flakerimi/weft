---
group: data
purpose: A dialog that creates or edits a record from a Weft field schema.
use: For making or editing a resource record from a generated `schema.<Name>Input`, with client validation, diffed PATCH updates and server error mapping.
avoid: For a confirmation with no fields, use ConfirmDialog; for a dialog whose content is not an entity form, use Dialog with Form.
adapts:
  input: Inherits Dialog's and the inner form controls' touch hit areas (at least 44 px).
  surface: Nothing changes in behaviour; text and spacing follow the surface's type scale.
  width: Full-screen when the viewport is narrow (under 640 px), and enum fields with four or fewer choices switch from a horizontal RadioGroup to a Select.
---
It has no stylesheet of its own: it composes `Dialog`, `Form`, `Stack`,
`Alert`, `FormField`, `Button` and the form controls, with
`useDateFields()` `DatePicker` and `InputTime`, and with `useFileFields()`
`FileUpload`.

`EntityDialog` pairs `Dialog` and `Form` around a generated `schema`
(`schema.ProductInput` from `weft gen`). In create mode (`record` null or
omitted) it starts each field from `defaults` (an object or factory function,
or the schema's empty value) and calls `create(body)` on submit. In edit mode
(`record` set) it populates the form from `record`, diffs the submitted values
against `record`, calls `update(record[idKey], changed)` with only the fields
that changed, and closes without a request or `saved` event when nothing
changed.

**Controls from the schema.** Each field in `schema` renders a `FormField`
whose label defaults to the sentence-cased field name (`firstName` →
`First name`, `unit_price` → `Unit price`) and whose control follows the rule:
- `enum` (or a `fields` entry's `items`) with four or fewer choices renders a
  horizontal `RadioGroup` on regular and wide viewports and a `Select` when
  narrow; five or more choices render a `Select`. An optional non-nullable
  enum prepends `labels.noneOption` (default `"None"`). A required number
  chosen from `items`, as a relation's id is from the related records,
  starts unchosen (`null`) unless `defaults` gives it or 0 is one of the
  choices: the control shows its `placeholder`, and the form says it is
  required, where it used to show "0".
- `kind: 'boolean'` (or `type: 'boolean'`) renders a `Checkbox` (or a `Switch`
  with `control: 'switch'`).
- `kind: 'number'` (or `type: 'number'`) renders an `InputNumber` with `min`
  and `max` from the rule and `step` from the field's `step` when given.
- `format: 'date'` (a Go field with the rule `date`) renders a `DatePicker`,
  and `format: 'datetime'` (any other `time.Time`) a `DatePicker` and an
  `InputTime` (hours and minutes) side by side in a `FieldGroup`, once
  `useDateFields()` is called in the setup of the island's component that
  draws the dialog (a `DataTable`'s too), not in the page's: each island is
  an app of its own in the browser, so a call outside it reaches only the
  server's render. Without it they are the browser's own
  `<Input type="date">` and `<Input type="datetime-local">`: only a page that
  calls it pays for the date controls and calendar. With them, the field's
  label is for the date, and the time is named `labels.timeOf(label)`
  (`"Starts, time"`). The draft holds what the wire holds: a date as midnight
  UTC (`2026-03-29T00:00:00Z`), shown and entered as written in every zone,
  and a datetime as an instant in UTC, shown and entered in the browser's
  zone (a date chosen before a time is at midnight there; a skipped DST time
  moves forward by the skipped hour; a repeated DST time uses the earlier
  occurrence). Go's zero time is empty. Both start empty (`null`), an emptied
  one is `null`, and an untouched one is left out of `update`, preserving a
  datetime's seconds. `wireToDate`, `dateToWire`, `wireToLocal`, `localToWire`
  and `wireTimeText` (for a column's `format`) are exported.
- `format: 'image'` and `format: 'file'` (a Go `*data.File` field) render a
  single-file `FileUpload` with `accept` and `max-size` from the rule and
  `upload` wired to `uploadFile` on the resource's upload route (`rule.upload`
  or `field.upload`) once `useFileFields()` is called in the island's setup
  (and a read-only line with the file's name, warning once in dev, without it).
  While uploading, submit is `aria-disabled` and Enter announces
  `labels.waitForUpload(name)`; a failed upload sets `labels.uploadFailed(name)`
  until retried or removed. Once uploaded, the draft holds `{ id }`. Without a
  chosen file on create, a nullable field sends `null` and a non-nullable one
  is omitted; on edit, removing sends `null` and an unchanged file is left out
  of the `update` PATCH.
- `email: true` renders `<Input type="email">`, `url: true` renders
  `<Input type="url">`, `control: 'textarea'` renders `Textarea`, and
  everything else scalar renders `<Input type="text">`. Non-scalar kinds
  (`list`, `record`, `object`) start as `[]` or `{}` and render only when
  given a `#<name>-field` slot.

**Customizing fields.** Without `fields`, every field in `schema` renders in
key order. `fields` takes an array of `EntityFieldConfig` objects
(`{ name, label, hint, description, placeholder, control, step, rows, items, hidden }`),
rendering only the fields listed, in order, each merged with `schema[f.name]`.
`#<name>-field="{ state, record, rule, field }"` replaces one field's control
inside its `FormField`, and `#default="{ state, record, schema }"` replaces the
field list while keeping the top `Alert` (`role="alert"`) and buttons.

**Errors.** Before calling `create` or `update`, `Form` checks every rendered
field against `schema` (requiring non-nullable numbers in edit mode). When
`create` or `update` rejects with Warp's `ApiError` shape
(`{ status, code, message, fields }`), field errors matching rendered fields
attach to their `FormField`s and focus moves to the first invalid control once
the form is not busy; unknown keys or a top-level `message` appear in the top
`Alert`; `code === 'network'` shows `labels.unreachable`, `'http'` shows
`labels.unavailable`, and any other error logs to `console.error` and shows
`labels.pageFailed`. Reopening or switching `record` resets the draft and errors.
