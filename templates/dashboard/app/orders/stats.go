package orders

import (
	"context"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
)

// Stats is the answer of GET /api/orders/stats: what the dashboard draws.
// Orders counts every order; the sums are over the newest statsMax of them.
type Stats struct {
	Orders   int           `json:"orders"`
	Revenue  float64       `json:"revenue"`
	Open     int           `json:"open"`
	ByStatus []StatusTotal `json:"by_status"`
	ByDay    []DayTotal    `json:"by_day"`
}

// StatusTotal is the orders of one status.
type StatusTotal struct {
	Status  string  `json:"status"`
	Orders  int     `json:"orders"`
	Revenue float64 `json:"revenue"`
}

// DayTotal is the orders placed on one day, named as 2026-03-29.
type DayTotal struct {
	Day     string  `json:"day"`
	Orders  int     `json:"orders"`
	Revenue float64 `json:"revenue"`
}

const (
	// statsDays is how many days ByDay has, the last of them today (UTC).
	statsDays = 14
	// statsMax is how many orders, newest first, the sums are over.
	statsMax = 1000
)

// statuses are an order's statuses, in the order the dashboard shows them;
// the model's enum lists the same.
var statuses = []string{"pending", "paid", "shipped"}

// stats adds the orders up by status and by the day they were placed. It
// reads them a page at a time through the store; an app with more orders
// than statsMax would add them up in the database instead.
func (m *module) stats(ctx context.Context, _ warp.None) (Stats, error) {
	s := Stats{ByStatus: make([]StatusTotal, len(statuses)), ByDay: make([]DayTotal, statsDays)}
	at := map[string]int{}
	for i, name := range statuses {
		s.ByStatus[i].Status, at[name] = name, i
	}
	first := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -(statsDays - 1))
	for i := range s.ByDay {
		s.ByDay[i].Day = first.AddDate(0, 0, i).Format(time.DateOnly)
	}
	const perPage = 100
	for page := 1; page <= statsMax/perPage; page++ {
		l, err := m.store.List(ctx, data.Query{Page: page, PerPage: perPage, Sort: "-placed"})
		if err != nil {
			return Stats{}, err
		}
		s.Orders = l.Total
		for _, o := range l.Items {
			s.Revenue += o.Total
			if o.Status == "pending" {
				s.Open++
			}
			if i, ok := at[o.Status]; ok {
				s.ByStatus[i].Orders++
				s.ByStatus[i].Revenue += o.Total
			}
			if day := int(o.Placed.UTC().Truncate(24*time.Hour).Sub(first) / (24 * time.Hour)); day >= 0 && day < statsDays && !o.Placed.Before(first) {
				s.ByDay[day].Orders++
				s.ByDay[day].Revenue += o.Total
			}
		}
		if page*perPage >= l.Total {
			break
		}
	}
	return s, nil
}
