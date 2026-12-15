// Command textile-zld-cetp-effluent-compliance-log keeps a dye house's daily
// effluent register: the flow, pH and TDS readings taken at each monitoring
// point, the flow-meter and CETP inlet meter notes that go with them, and the
// consented limits — typed in from the unit's own Consent to Operate — that
// those readings are checked against.
//
// It is built around the fact that in this register a missing day is itself the
// violation. A day with no reading reads as MISSING, never as compliant and
// never as nought discharge, the gaps are the loudest thing on the page, and
// the summary counts them.
//
// The register is append-only. There is no route that edits or deletes an
// entry. The recording time is taken from the clock inside the save path, the
// reading date is the operator's own separate assertion, and any reading
// written after the day it claims is marked as logged late on the register and
// on every export. Entries are hash-chained, and the verify operation names the
// entry where the chain breaks.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind.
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
	addr := flag.String("addr", "127.0.0.1:20611", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./textile-zld-cetp-effluent-compliance-log-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("textile-zld-cetp-effluent-compliance-log: %v", err)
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
	out.Printf("Textile ZLD & CETP effluent compliance log")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
