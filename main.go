// Command aerb-elora-radiation-safety-tld is a radiation-safety register for
// a diagnostic X-ray, CT, mammography or dental-radiology centre in India: the
// X-ray units with their AERB e-LORA licence and QA tests, the radiation
// workers with their quarterly TLD badges and dose records, a 90/60/30-day due
// board, and a vault for the layout approval, RSO certificate and type
// approval.
//
// It is one binary using only the Go standard library. It serves a web
// interface on the loopback address and keeps everything in one JSON file and
// a vault folder beside it on this machine. It makes no outbound network
// connection: nothing is sent to AERB, to e-LORA, to a TLD service or anywhere
// else.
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
	data := flag.String("data", "./aerb-elora-radiation-safety-tld-data.json", "path to the local data file (the vault folder sits beside it)")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("aerb-elora-radiation-safety-tld: %v", err)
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
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("AERB e-LORA radiation safety & TLD dosimetry register")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  vault     %s", store.VaultDir())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
