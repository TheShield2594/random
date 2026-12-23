// Pulse answers "when did I last do that?". This is the Go port, kept to compare with the Blood
// version. The environment variables are the same.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func env(name, fallback string) string { return cmp.Or(os.Getenv(name), fallback) }

func run() error {
	host, port := env("PULSE_HOST", "127.0.0.1"), env("PULSE_PORT", "4747")
	password, path := os.Getenv("PULSE_PASSWORD"), env("PULSE_DB", "pulse.db")

	ip := net.ParseIP(host)
	if ip.To4() == nil {
		return fmt.Errorf("PULSE_HOST=%s isn't an IPv4 address", host)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return fmt.Errorf("PULSE_PORT=%s isn't a port", port)
	}
	if password != "" && len(password) < 8 {
		return errors.New("PULSE_PASSWORD needs at least 8 characters")
	}
	if password == "" && !ip.IsLoopback() && os.Getenv("PULSE_OPEN") != "1" {
		return fmt.Errorf("listening on %s lets other machines in. Set PULSE_PASSWORD, or PULSE_OPEN=1 if something else guards it", host)
	}
	zone, err := time.LoadLocation(env("TZ", "UTC"))
	if err != nil {
		return fmt.Errorf("TZ=%s isn't a time zone this machine knows. Use a name such as Europe/Paris", os.Getenv("TZ"))
	}
	store, err := openStore(path)
	if err != nil {
		return fmt.Errorf("couldn't open the database: %w", err)
	}
	defer store.close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	listener, err := net.Listen("tcp4", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	log.Printf("Pulse is at http://%s:%s, keeping its data in %s", host, port, path)
	a := &app{store: store, zone: zone, password: password}
	server := &http.Server{Handler: a.handler(), ReadTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	ending, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(ending)
}

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal("pulse: ", err)
	}
}
