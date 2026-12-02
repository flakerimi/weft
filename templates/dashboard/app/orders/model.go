// Package orders keeps the orders: the model, kept in the orders table, and
// its six routes under /api/orders. weft scaffold wrote it; it is yours to
// change.
package orders

import (
	"time"

	"github.com/flakerimi/weft/warp/data"
)

// Order is one order. Its id and two times come from data.Record and are set
// by the store.
type Order struct {
	data.Record
	Customer string    `json:"customer" warp:"required" data:"sort,search"`
	Total    float64   `json:"total" warp:"required" data:"sort"`
	Status   string    `json:"status" warp:"required,enum=pending|paid|shipped" data:"sort,filter"`
	Placed   time.Time `json:"placed" warp:"required,date" data:"sort"`
}
