// Package customers keeps the customers: the model, kept in the customers
// table, and its six routes under /api/customers. weft scaffold wrote it; it
// is yours to change.
package customers

import "github.com/flakerimi/weft/warp/data"

// Customer is one customer, whom an order belongs to (app/orders). Its id and
// two times come from data.Record and are set by the store.
type Customer struct {
	data.Record
	Name  string `json:"name" warp:"required" data:"sort,search"`
	Email string `json:"email" warp:"email" data:"sort,search"`
}
