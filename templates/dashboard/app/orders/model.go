// Package orders keeps the orders: the model, kept in the orders table, and
// its six routes under /api/orders. weft scaffold wrote it; it is yours to
// change.
package orders

import (
	"time"

	"github.com/flakerimi/weft/warp/data"
)

// Order is one order. It belongs to a customer: customer_id names a row of
// the customers table (app/customers), which the database holds it to, and
// Customer is that row's id and name, filled in for whoever reads the order.
// Its id and two times come from data.Record and are set by the store.
type Order struct {
	data.Record
	CustomerID int64     `json:"customer_id" warp:"required" data:"sort,filter,belongs_to=customers"`
	Customer   *data.Ref `json:"customer,omitempty" warp:"readonly"`
	Total      float64   `json:"total" warp:"required" data:"sort"`
	Status     string    `json:"status" warp:"required,enum=pending|paid|shipped" data:"sort,filter"`
	Placed     time.Time `json:"placed" warp:"required,date" data:"sort"`
}
