package orders

import (
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/data"
)

type module struct {
	store *data.Store[Order]
}

func (*module) Name() string { return "orders" }

// Register adds the six routes of the orders, each behind its permission:
// orders:read to list, all and show, orders:create, orders:edit and
// orders:delete; and GET /api/orders/stats, what the dashboard draws, behind
// orders:read.
func (m *module) Register(app *warp.App) error {
	m.store = data.NewStore[Order](data.For(app), "orders")
	data.Resource(app, "/orders", m.store, data.PerAction(auth.Per("orders")))
	warp.Get(app, "/orders/stats", m.stats, warp.Name("stats"), auth.Can("orders:read"))
	return nil
}

// Module returns the module, for app/modules.go to list.
func Module() warp.Module { return &module{} }
