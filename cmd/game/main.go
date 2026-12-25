// Command game serves one player's root: identity, calculator, and ledger.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/unmango/game/identity"
	"github.com/unmango/game/ledger"
	"github.com/unmango/game/server"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data-dir", defaultDataDir(), "directory holding the identity and ledger files")
	flag.Parse()

	id, err := identity.LoadOrGenerate(*dataDir, time.Now())
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("identity %x created %s", id.PublicKey(), id.CreatedAt.Format(time.RFC3339))

	progress, err := ledger.Open(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer progress.Close()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(id, progress),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Printf("listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	// An append in flight must answer before the ledger closes, or its client
	// retries an event that is already recorded.
	<-drained
}

func defaultDataDir() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return fmt.Sprintf("%s/unmango-game", dir)
	}
	return ".game"
}
