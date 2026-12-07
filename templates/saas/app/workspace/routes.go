// Package workspace keeps each signed-in shop's customers and orders.
package workspace

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/auth"
	"github.com/flakerimi/weft/warp/data"
)

type Customer struct {
	data.Record
	AccountID int64  `json:"account_id" data:"filter"`
	Name      string `json:"name" data:"sort,search"`
}

type Order struct {
	data.Record
	AccountID  int64     `json:"account_id" data:"filter"`
	CustomerID int64     `json:"customer_id" data:"belongs_to=customers,filter"`
	Customer   *data.Ref `json:"customer,omitempty" warp:"readonly"`
	TotalCents int64     `json:"total_cents" data:"sort"`
	Status     string    `json:"status" data:"filter"`
}

type CustomerDetails struct {
	Name string `json:"name" warp:"required,max=120"`
}

type OrderDetails struct {
	CustomerID int64  `json:"customer_id" warp:"required,min=1"`
	TotalCents int64  `json:"total_cents" warp:"min=0,max=999999999"`
	Status     string `json:"status" warp:"required,enum=waiting|paid|packed|shipped"`
}

type StatusChange struct {
	Status string `json:"status" warp:"required,enum=waiting|paid|packed|shipped"`
}

type updateInput struct {
	ID   int64        `path:"id"`
	Body StatusChange `body:"json"`
}

type Overview struct {
	Customers int `json:"customers"`
	Orders    int `json:"orders"`
	Waiting   int `json:"waiting"`
	Paid      int `json:"paid"`
	Packed    int `json:"packed"`
}

type module struct {
	db        *data.DB
	customers *data.Store[Customer]
	orders    *data.Store[Order]
}

func Module() warp.Module    { return &module{} }
func (*module) Name() string { return "workspace" }

func (m *module) Register(app *warp.App) error {
	db := data.For(app)
	m.db = db
	m.customers = data.NewStore[Customer](db, "customers")
	m.orders = data.NewStore[Order](db, "orders")
	access := auth.Can("workspace:use")
	warp.Get(app, "/customers", m.listCustomers, access, warp.Name("customers"))
	warp.Post(app, "/customers", m.createCustomer, access, warp.Name("createCustomer"))
	warp.Get(app, "/orders", m.listOrders, access, warp.Name("orders"))
	warp.Post(app, "/orders", m.createOrder, access, warp.Name("createOrder"))
	warp.Patch(app, "/orders/{id}", m.updateOrder, access, warp.Name("updateOrder"))
	warp.Get(app, "/orders/overview", m.overview, access, warp.Name("overview"))
	return nil
}

// The guard supplies the account. Every list replaces any account filter in
// the URL, including for staff and the owner. Account IDs have no write route.
func account(ctx context.Context) int64 {
	user, _ := auth.UserOf(ctx)
	return user.ID
}

func scoped(ctx context.Context, q data.Query) data.Query {
	if q.Filter == nil {
		q.Filter = make(map[string]string)
	}
	q.Filter["account_id"] = strconv.FormatInt(account(ctx), 10)
	return q
}
func (m *module) listCustomers(ctx context.Context, q data.Query) (data.List[Customer], error) {
	return m.customers.List(ctx, scoped(ctx, q))
}
func (m *module) listOrders(ctx context.Context, q data.Query) (data.List[Order], error) {
	return m.orders.List(ctx, scoped(ctx, q))
}
func (m *module) createCustomer(ctx context.Context, in CustomerDetails) (Customer, error) {
	c := Customer{AccountID: account(ctx), Name: in.Name}
	err := m.customers.Create(ctx, &c)
	return c, err
}

// Report the same missing record whether the ID belongs to another account or is absent.
func checkOwnership(err error, recordAccount, currentAccount int64, missing string) error {
	if err != nil {
		var apiErr *warp.Error
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
			return err
		}
	} else if recordAccount == currentAccount {
		return nil
	}
	return warp.NotFound(missing)
}

func (m *module) createOrder(ctx context.Context, in OrderDetails) (Order, error) {
	c, err := m.customers.Get(ctx, in.CustomerID)
	if err := checkOwnership(err, c.AccountID, account(ctx), "There is no such customer."); err != nil {
		return Order{}, err
	}
	o := Order{AccountID: c.AccountID, CustomerID: c.ID, TotalCents: in.TotalCents, Status: in.Status}
	err = m.orders.Create(ctx, &o)
	return o, err
}
func (m *module) updateOrder(ctx context.Context, in updateInput) (Order, error) {
	var order Order
	err := m.db.Tx(ctx, func(ctx context.Context) error {
		var err error
		order, err = m.orders.GetForUpdate(ctx, in.ID)
		if err := checkOwnership(err, order.AccountID, account(ctx), "There is no such order."); err != nil {
			return err
		}
		if order.Status == in.Body.Status {
			return nil
		}
		next := map[string]string{"waiting": "paid", "paid": "packed", "packed": "shipped"}
		if in.Body.Status == "" || next[order.Status] != in.Body.Status {
			return warp.Conflict("The order cannot move to that status. Refresh its current status.")
		}
		order, err = m.orders.Update(ctx, order.ID, &Order{Status: in.Body.Status}, []string{"status"})
		return err
	})
	return order, err
}
func (m *module) overview(ctx context.Context, _ warp.None) (Overview, error) {
	customers, err := m.customers.List(ctx, scoped(ctx, data.Query{PerPage: 1}))
	if err != nil {
		return Overview{}, err
	}
	out := Overview{Customers: customers.Total}
	for _, bucket := range []struct {
		status string
		count  *int
	}{
		{"", &out.Orders}, {"waiting", &out.Waiting}, {"paid", &out.Paid}, {"packed", &out.Packed},
	} {
		q := scoped(ctx, data.Query{PerPage: 1})
		if bucket.status != "" {
			q.Filter["status"] = bucket.status
		}
		page, err := m.orders.List(ctx, q)
		if err != nil {
			return Overview{}, err
		}
		*bucket.count = page.Total
	}
	return out, nil
}
