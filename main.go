// Command branded-consignment-tracking-link gives a small transporter what the
// big logistics companies have: a "track your shipment" link per consignment
// note, under the transporter's own name and colour, that the customer opens
// instead of calling the office.
//
// It is one binary with no dependencies outside the Go standard library and
// it keeps everything in one JSON file. It listens on two addresses:
//
//   - the office address (-addr, loopback by default): booking, the board,
//     the WhatsApp reply inbox and settings. Never expose this one.
//   - the public address (-public-addr, off by default): only the customer's
//     tracking pages (/t/…) and the driver's one-tap update pages (/u/…),
//     each reachable only by its own unguessable link.
//
// The tool makes no outbound network connection of any kind. WhatsApp
// messages are click-to-chat links the owner taps on their own phone; replies
// come back by pasting them into the inbox.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

//go:embed tpl/*.html
var tplFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "office address: booking and settings; keep it on loopback")
	publicAddr := flag.String("public-addr", "", "public address for tracking and driver pages, e.g. 0.0.0.0:8081; empty = off")
	data := flag.String("data", "./branded-consignment-tracking-link-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *publicAddr, *data); err != nil {
		log.Fatalf("branded-consignment-tracking-link: %v", err)
	}
}

func run(addr, publicAddr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	app, err := NewApp(store, ui, tplFiles, time.Now)
	if err != nil {
		return err
	}

	office, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("Branded consignment tracking link")
	out.Printf("  office    http://%s", office.Addr().String())
	if host, _, err := net.SplitHostPort(office.Addr().String()); err == nil {
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			out.Printf("  WARNING   the office address is reachable from the network; anyone who can reach it can edit your book")
		}
	}
	out.Printf("  data file %s", store.Path())

	errs := make(chan error, 2)
	serve := func(l net.Listener, h http.Handler) {
		srv := &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       2 * time.Minute,
		}
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}
	if publicAddr != "" {
		public, err := net.Listen("tcp", publicAddr)
		if err != nil {
			return fmt.Errorf("could not listen on %s: %w", publicAddr, err)
		}
		out.Printf("  public    http://%s  (tracking and driver pages only)", public.Addr().String())
		go serve(public, app.PublicHandler())
	} else {
		out.Printf("  public    off — start with -public-addr to let customers open their links")
	}
	out.Printf("  offline   the tool itself sends nothing anywhere; stop with Ctrl-C")
	go serve(office, app.OfficeHandler())
	return <-errs
}
