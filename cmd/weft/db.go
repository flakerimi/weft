package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"time"
)

func dbCmd(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	defer stop()
	appDir, code, ok := appCommand("db", args, stdout, stderr)
	if !ok {
		return code
	}
	if !makesApp(appDir) {
		fmt.Fprintf(stderr, "weft db: %s, as no package it is built from calls warp.New; add data.Module() to a warp.App first.\n", errNoWarpApp)
		return 1
	}
	bin := devBinary(appDir)
	if !goBuild(ctx, "db", appDir, bin, stderr) {
		if ctx.Err() != nil {
			return 130
		}
		fmt.Fprintf(stderr, "weft db: go build failed; fix what its output above says and run weft db again.\n")
		return 1
	}
	port, err := freePort("db")
	if err != nil {
		return fail(stderr, "db", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, describeWithin)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin)
	cmd.Dir = appDir
	cmd.Env = append(os.Environ(), "WARP_DB_DIFF=1", "PORT="+strconv.Itoa(port), "HOST=127.0.0.1")
	cmd.Stdout, cmd.Stderr = stdout, raw(stderr)
	cmd.WaitDelay = time.Second
	if runtime.GOOS == "windows" {
		cmd.Cancel = func() error { stopGroup(cmd); return nil }
		err = startGroup(cmd)
		if err == nil {
			err = cmd.Wait()
			stopGroup(cmd)
		}
	} else {
		err = cmd.Run()
	}
	switch {
	case ctx.Err() != nil:
		return 130
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		fmt.Fprintf(stderr, "weft db: the app did not finish comparing the database within %d s; check DB_URL in .env and run weft db again.\n", int(describeWithin.Seconds()))
		return 1
	case err != nil:
		return 1
	default:
		return 0
	}
}
