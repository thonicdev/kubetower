package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"

	"golang.org/x/sync/errgroup"
)

// A Go server with no pprof: it listens and waits.
func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(ln.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		for {
			c, err := ln.Accept()
			if err != nil {
				return err
			}
			_ = c.Close()
		}
	})
	<-ctx.Done()
	_ = ln.Close()
}
