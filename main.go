// Command fire-extinguisher-refill-compliance is a register of every
// extinguisher a fire-safety AMC contractor looks after, across every client
// site, and it answers one question about each of them: when is it due, and what
// says so.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network connection
// of any kind: no telemetry, no update check, no SMS gateway, no messaging API,
// and no link to any fire service or municipal portal.
//
// # What it will not do
//
// It ships no refill intervals and no hydrostatic-test intervals. Not one, and
// not as an example. Those figures are specified by standards, they differ by
// extinguishing medium and capacity, they are not the same in India and the
// Philippines, and they are revised. A technician reads a due date off a screen
// in a stairwell and acts on it; a figure this program had invented would be
// acted on too. So the interval table starts empty, the interface shows the shape
// it has to be filled in with, every line records the standard and the edition it
// was read from, and a unit with no interval against it reads "no interval set"
// and never "not due".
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

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./fire-extinguisher-refill-compliance-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("fire-extinguisher-refill-compliance: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Fire extinguisher refill and compliance tracker")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	out.Printf("  intervals this tool ships none — enter yours, with the edition you read them in")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
