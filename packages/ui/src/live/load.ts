// What DataTable loads on demand for `live`: the page's stream. A module of
// its own, which nothing imports statically, so that an app that also
// imports live.ts (useLive, useLiveSeries) has no module both imported and
// loaded on demand, which a build warns about; live.ts comes with it only
// when nothing else has brought it.
export { subscribe } from './live.ts'
