package data

import (
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/events"
)

// ResourceOption changes the routes Resource registers.
type ResourceOption func(*resourceConfig)

type resourceConfig struct {
	each     []warp.RouteOption
	per      []func(action string) []warp.RouteOption
	byAction bool
}

// ByAction names the six routes by the action alone (list, all, show,
// create, update, remove), as a resource whose path ends in its module's
// name is named without it. It is for a module that keeps one resource under
// another name than its own: weft scaffold writes it for events in the
// module eventsapp, so the client reads api.eventsapp.list.
func ByAction() ResourceOption {
	return func(c *resourceConfig) { c.byAction = true }
}

// Each gives all six routes of a resource the options opts.
func Each(opts ...warp.RouteOption) ResourceOption {
	return func(c *resourceConfig) { c.each = append(c.each, opts...) }
}

// PerAction gives each route of a resource the options fn returns for its
// action: list, show, create, update or remove, and all has list's. fn is
// called once per action, when Resource registers, and its options come after
// every Each's. This is how a permission per action is attached.
func PerAction(fn func(action string) []warp.RouteOption) ResourceOption {
	return func(c *resourceConfig) {
		if fn != nil {
			c.per = append(c.per, fn)
		}
	}
}

// patchInput is the input of a resource's update: the id from the path and
// the record as the body.
type patchInput[T any] struct {
	ID   int64 `path:"id"`
	Body T     `body:"json"`
}

// resourcePath is a path of static segments of letters, digits, -, _ and .,
// such as /products or /shop/order-items.
var resourcePath = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)

// goodPath reports whether path is one Resource takes, leaving /api aside:
// static segments, none of them . or .. alone.
func goodPath(path string) bool {
	return resourcePath.MatchString(path) &&
		!slices.ContainsFunc(strings.Split(path, "/"), func(s string) bool { return s == "." || s == ".." })
}

// selfChecker is a model with a check across its fields.
type selfChecker interface {
	Validate(ctx context.Context) error
}

// Resource registers the six routes of the records store keeps, under path,
// which is written like /products. They are named list, all, show, create,
// update and remove, whatever the options say, when the path's last segment is the
// name of the module registering them; otherwise each name has that segment
// and _ in front (variants_list, order-items_show), which weft gen writes as
// api.products.variantsList, so a module may hold more than one resource. Two
// resources of one module whose paths end in the same segment are a mistake.
//
//   - list: GET path takes a Query and answers a List[T], as Store.List does.
//   - all: GET path/all takes an AllQuery and answers the Refs Store.All does,
//     for a relation's picker, with list's options.
//   - show: GET path/{id} answers the record, or 404.
//   - create: POST path takes a record as its body and answers it made, with
//     201. Its rules and its own Validate method, when it has one, are
//     checked; id, created_at and updated_at are never read.
//   - update: PATCH path/{id} takes a record as its body and writes only the
//     fields the body sent, checking their rules alone. When the model has a
//     method Validate(ctx context.Context) error, it is called on the stored
//     record with the sent fields laid over it, in the transaction that then
//     writes them, and its error is answered as a handler's is. With no field
//     sent it answers the record as it is, unchecked.
//   - remove: DELETE path/{id} answers 204, or 404.
//
// A PATCH or DELETE of an id no record has is a 404 only when the request is
// otherwise well formed: the body is read and checked before the record is
// looked for, so a PATCH with a body it refuses gets that 400 or 422 first.
//
// A value another record has in a unique field is a 422 on that field. Call
// it from a module's Register; a mistake is reported by the app.
func Resource[T any](app *warp.App, path string, store *Store[T], opts ...ResourceOption) {
	// /api alone is refused too, since its routes would be /api/{id}. Every
	// /api in front is dropped from the path suggested: /api/api/products is
	// to be /products.
	rest, ok := strings.CutPrefix(path, "/api")
	for ok && (rest == "/api" || strings.HasPrefix(rest, "/api/")) {
		rest = rest[len("/api"):]
	}
	if ok && goodPath(rest) {
		app.Mistake("data.Resource was given the path %q; write it without /api, as %s.", path, rest)
		return
	}
	if !goodPath(path) || ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		app.Mistake("data.Resource was given the path %q; write it like /products.", path)
		return
	}
	if store == nil {
		app.Mistake("data.Resource was given a nil store for %s; make one with data.NewStore in the module's Register.", path)
		return
	}
	if store.t == nil {
		return // the store reported its own mistake, which the routes would repeat
	}
	if !store.db.checkTitle(store.t) {
		return
	}
	var cfg resourceConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	segment := path[strings.LastIndex(path, "/")+1:]
	name := func(action string) string {
		if segment == app.Module() || cfg.byAction {
			return action
		}
		return segment + "_" + action
	}
	// Two resources on one last segment would have one set of names: one
	// sentence of data's, not five of the core's, and no routes.
	for _, r := range app.Routes() {
		if r.Module == app.Module() && slices.ContainsFunc([]string{"list", "all", "show", "create", "update", "remove"}, func(a string) bool { return r.Name == name(a) }) {
			app.Mistake("data.Resource was given %s in module %q, which already has a route named %q (%s %s); give it a path whose last segment differs, or a module of its own.",
				path, r.Module, r.Name, r.Method, strings.TrimPrefix(r.Path, "/api"))
			return
		}
	}
	perOpts := map[string][]warp.RouteOption{}
	for _, action := range []string{"list", "show", "create", "update", "remove"} {
		var out []warp.RouteOption
		for _, fn := range cfg.per {
			out = append(out, fn(action)...)
		}
		perOpts[action] = out
	}
	perOpts["all"] = perOpts["list"]
	options := func(action string) []warp.RouteOption {
		out := slices.Clone(cfg.each)
		out = append(out, perOpts[action]...)
		return append(out, warp.Name(name(action)))
	}
	one := path + "/{id}"
	listOpts := options("list")
	events.DeclareResourceTopic(app, store.name, warp.PermissionOf(listOpts...))
	warp.Get(app, path, func(ctx context.Context, q Query) (List[T], error) {
		return store.List(ctx, q)
	}, listOpts...)
	warp.Get(app, path+"/all", func(ctx context.Context, q AllQuery) ([]Ref, error) {
		return store.All(ctx, q)
	}, options("all")...)
	warp.Get(app, one, func(ctx context.Context, in ID) (T, error) {
		return store.Get(ctx, in.ID)
	}, options("show")...)
	warp.Post(app, path, func(ctx context.Context, v T) (T, error) {
		err := store.Create(ctx, &v)
		return v, err
	}, options("create")...)
	checks := reflect.PointerTo(reflect.TypeFor[T]()).Implements(reflect.TypeFor[selfChecker]())
	warp.Patch(app, one, func(ctx context.Context, in patchInput[T]) (T, error) {
		sent := warp.SentKeys(ctx)
		if len(sent) == 0 || !checks {
			return store.Update(ctx, in.ID, &in.Body, sent)
		}
		var out T
		if _, _, err := store.ready(ctx); err != nil { // before Tx, which needs the database
			return out, err
		}
		err := store.db.Tx(ctx, func(ctx context.Context) error {
			merged, err := store.GetForUpdate(ctx, in.ID)
			if err != nil {
				return err
			}
			store.t.copyFields(reflect.ValueOf(&merged).Elem(), reflect.ValueOf(&in.Body).Elem(), sent)
			if err := any(&merged).(selfChecker).Validate(ctx); err != nil {
				return err
			}
			out, err = store.Update(ctx, in.ID, &merged, sent)
			return err
		})
		return out, err
	}, options("update")...)
	warp.Delete(app, one, func(ctx context.Context, in ID) (warp.None, error) {
		return warp.None{}, store.Delete(ctx, in.ID)
	}, options("remove")...)
	registerFileRoutes(app, store, path, segment, name, append(slices.Clone(cfg.each), perOpts["create"]...), append(slices.Clone(cfg.each), perOpts["show"]...))
}

// copyFields sets the fields of dst named by their json names to src's. A
// name with no column is left for Store.Update to refuse.
func (t *table) copyFields(dst, src reflect.Value, names []string) {
	for _, name := range names {
		if c := t.col(name); c != nil && !c.auto {
			dst.FieldByIndex(c.index).Set(src.FieldByIndex(c.index))
		} else if rel := t.manyToManyRelByName(name); rel != nil {
			dst.FieldByIndex(rel.index).Set(src.FieldByIndex(rel.index))
		}
	}
}
