// Command liveapp is the Warp app that packages/vite/test/live-browser.test.ts
// drives in headless Chrome: data on SQLite, events, live, and an unguarded
// products resource, serving a page build. It is in dbtest, the module that
// may require a database driver, since warp never imports one.
//
// Usage: liveapp -addr 127.0.0.1:<port> -db <file> -dist <page build> [-max-streams <n>]
//
// It stops cleanly on SIGTERM or SIGINT, so the test restarts it on the same
// address with the same database, as a deploy restarts an app.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/flakerimi/weft/warp"
	"github.com/flakerimi/weft/warp/data"
	"github.com/flakerimi/weft/warp/events"
	"github.com/flakerimi/weft/warp/live"

	_ "modernc.org/sqlite"
)

// Product is the record the page's live table lists.
type Product struct {
	data.Record
	Name string `json:"name" warp:"required,max=120"`
}

// products is the module that declares the resource, as an app's module does.
type products struct{}

func (products) Name() string { return "products" }

func (products) Register(app *warp.App) error {
	data.Resource(app, "/products", data.NewStore[Product](data.For(app), "products"))
	return nil
}

type sales struct{}

func (sales) Name() string { return "sales" }

func (sales) Register(app *warp.App) error {
	events.For(app).Topic("sales", events.Public)
	events.For(app).Topic("extra", events.Public)
	events.For(app).Topic("more", events.Public)
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "the address to listen on")
	db := flag.String("db", "", "the SQLite database file")
	dist := flag.String("dist", "", "the page build to serve")
	maxStreams := flag.Int("max-streams", 1000, "LIVE_MAX_STREAMS")
	flag.Parse()
	if *db == "" || *dist == "" {
		fmt.Fprintln(os.Stderr, "liveapp: -db and -dist are required; pass the database file and the page build.")
		os.Exit(2)
	}
	app := warp.New(warp.ConfigFrom(map[string]string{
		"DB_DRIVER":        "sqlite",
		"DB_URL":           *db,
		"LIVE_MAX_STREAMS": strconv.Itoa(*maxStreams),
	}))
	app.Use(data.Module(), events.Module(), live.Module(), products{}, sales{})
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "liveapp: cannot listen on %s (%v); pass a free -addr.\n", *addr, err)
		os.Exit(1)
	}
	// The test reads this line to learn the port and that the app is up.
	fmt.Printf("listening on http://%s\n", ln.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := app.Run(ctx, ln, os.DirFS(*dist)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
