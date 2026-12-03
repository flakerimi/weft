package customers

import (
	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/data"
)

type module struct{}

func (module) Name() string { return "customers" }

// Register adds the six routes of the customers, each behind its permission:
// customers:read to list, all and show, customers:create, customers:edit and
// customers:delete.
func (module) Register(app *warp.App) error {
	store := data.NewStore[Customer](data.For(app), "customers")
	data.Resource(app, "/customers", store, data.PerAction(auth.Per("customers")))
	return nil
}

// Module returns the module, for app/modules.go to list.
func Module() warp.Module { return module{} }
