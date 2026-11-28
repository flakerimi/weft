package dbtest

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/warptest"
)

type SoftItem struct {
	data.SoftRecord
	Name   string  `json:"name" warp:"required,unique" data:"sort,search"`
	Price  float64 `json:"price" data:"sort"`
	Status string  `json:"status" data:"filter"`
}

func TestSoftDeleteAllEngines(t *testing.T) {
	engines := []struct {
		name string
		vars func(t *testing.T) map[string]string
	}{
		{"sqlite", func(t *testing.T) map[string]string { return env(dbFile(t)) }},
		{"postgres", pgEnv},
		{"mysql", mysqlEnv},
	}
	for _, eng := range engines {
		t.Run(eng.name, func(t *testing.T) {
			vars := eng.vars(t)
			var s *data.Store[SoftItem]
			var db *data.DB
			warptest.New(t, vars, data.Module(), stores{"products", func(d *data.DB) {
				db = d
				s = data.NewStore[SoftItem](d, "products")
			}})
			cl := &clock{now: time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)}
			db.SetClock(cl.Now)

			a := SoftItem{Name: "Lamp", Price: 12.5, Status: "live"}
			b := SoftItem{Name: "Desk", Price: 80, Status: "draft"}
			if err := s.Create(ctx, &a); err != nil {
				t.Fatal(err)
			}
			if err := s.Create(ctx, &b); err != nil {
				t.Fatal(err)
			}
			if a.DeletedAt != nil || b.DeletedAt != nil {
				t.Fatalf("DeletedAt on create = %v, %v", a.DeletedAt, b.DeletedAt)
			}

			// Duplicate while active is refused with 422 on name.
			var we *warp.Error
			if err := s.Create(ctx, &SoftItem{Name: "Lamp"}); !errors.As(err, &we) || we.Status != 422 || we.Fields["name"] != "This is already taken." {
				t.Fatalf("duplicate active Create = %v", err)
			}

			// Soft delete Lamp.
			cl.set(cl.Now().Add(time.Hour))
			if err := s.Delete(ctx, a.ID); err != nil {
				t.Fatal(err)
			}
			// Second delete is 404.
			if err := s.Delete(ctx, a.ID); !isNotFound(err) {
				t.Fatalf("second Delete = %v, want 404", err)
			}
			// Get, First, Update, Count, List all treat Lamp as gone.
			if _, err := s.Get(ctx, a.ID); !isNotFound(err) {
				t.Fatalf("Get after soft delete = %v, want 404", err)
			}
			if _, ok, err := s.First(ctx, "name", "Lamp"); err != nil || ok {
				t.Fatalf("First after soft delete = %v, %v", ok, err)
			}
			if _, err := s.Update(ctx, a.ID, &SoftItem{Price: 99}, []string{"price"}); !isNotFound(err) {
				t.Fatalf("Update after soft delete = %v, want 404", err)
			}
			if n, err := s.Count(ctx); err != nil || n != 1 {
				t.Fatalf("Count after soft delete = %d, %v; want 1", n, err)
			}
			l, err := s.List(ctx, data.Query{})
			if err != nil || l.Total != 1 || !reflect.DeepEqual(idsOf(l), []int64{b.ID}) {
				t.Fatalf("List after soft delete = %+v, %v", l, err)
			}

			// The row is still in the database with deleted_at set!
			var rawCount int
			if err := db.QueryRow(ctx, "SELECT count(*) FROM "+quoteIdent(eng.name, "products")+" WHERE "+quoteIdent(eng.name, "deleted_at")+" IS NOT NULL").Scan(&rawCount); err != nil || rawCount != 1 {
				t.Fatalf("raw soft-deleted row count = %d, %v; want 1", rawCount, err)
			}

			// Creating a new record with the soft-deleted record's unique Name succeeds!
			c := SoftItem{Name: "Lamp", Price: 15, Status: "live"}
			if err := s.Create(ctx, &c); err != nil {
				t.Fatalf("Create reusing soft-deleted unique Name = %v", err)
			}
			if c.ID <= b.ID {
				t.Fatalf("new ID = %d", c.ID)
			}
			// Soft-deleting the second Lamp also succeeds (two soft-deleted rows with Name="Lamp").
			if err := s.Delete(ctx, c.ID); err != nil {
				t.Fatalf("Delete second Lamp = %v", err)
			}
		})
	}
}

// S4: Turning an existing table with a unique field from data.Record into
// data.SoftRecord replaces Warp's earlier full unique index with the
// active-only unique index in the same startup migration.
func TestMigrateHardUniqueTableToSoftRecordAllEngines(t *testing.T) {
	engines(t, func(t *testing.T, vars map[string]string) {
		type HardV1 struct {
			data.Record
			Name string `json:"name" warp:"required,unique"`
		}
		var s1 *data.Store[HardV1]
		c1 := warptest.New(t, vars, data.Module(), stores{"products", func(d *data.DB) {
			s1 = data.NewStore[HardV1](d, "products")
		}})
		first := HardV1{Name: "Lamp"}
		if err := s1.Create(ctx, &first); err != nil {
			t.Fatal(err)
		}
		c1.App.Stop(ctx)

		type SoftV2 struct {
			data.SoftRecord
			Name string `json:"name" warp:"required,unique"`
		}
		var s2 *data.Store[SoftV2]
		warptest.New(t, vars, data.Module(), stores{"products", func(d *data.DB) {
			s2 = data.NewStore[SoftV2](d, "products")
		}})
		// Active duplicate is still refused with 422 on name.
		var we *warp.Error
		if err := s2.Create(ctx, &SoftV2{Name: "Lamp"}); !errors.As(err, &we) || we.Status != 422 || we.Fields["name"] != "This is already taken." {
			t.Fatalf("duplicate active Create after migration = %v", err)
		}
		// Soft-delete the V1 row, then creating a new active "Lamp" succeeds!
		if err := s2.Delete(ctx, first.ID); err != nil {
			t.Fatalf("soft Delete V1 row = %v", err)
		}
		second := SoftV2{Name: "Lamp"}
		if err := s2.Create(ctx, &second); err != nil {
			t.Fatalf("Create reusing soft-deleted name after V1->V2 migration = %v", err)
		}
	})
}

func quoteIdent(engine, name string) string {
	if engine == "mysql" {
		return "`" + name + "`"
	}
	return `"` + name + `"`
}
