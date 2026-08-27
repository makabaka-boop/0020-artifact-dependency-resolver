// Command server is the artifact repository HTTP service entrypoint.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"artifactrepo/internal/artifact"
	"artifactrepo/internal/config"
	"artifactrepo/internal/httpapi"
	"artifactrepo/internal/resolve"
	"artifactrepo/internal/retention"
	"artifactrepo/internal/storage"
	"artifactrepo/internal/store"

	_ "github.com/lib/pq"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	st, err := store.New(ctx, cfg.DBURL)
	cancel()
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	storageDir, err := storage.New(cfg.StorageDir)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}

	artifactSvc := artifact.New(st, storageDir)
	resolver := resolve.New(st)
	api := httpapi.New(artifactSvc, resolver, st, st, cfg.MaxUploadMB)

	// Background retention cleanup task (runs periodically; also started so a
	// unit sweep is possible at runtime via config).
	retentionPolicy := retention.Default()
	if err := retentionPolicy.Validate(); err != nil {
		log.Fatalf("retention policy: %v", err)
	}
	retentionTask := retention.New(st, storageDir, retentionPolicy)
	retentionCtx, retentionCancel := context.WithCancel(context.Background())
	defer retentionCancel()
	go func() {
		if cfg.RetentionInterval <= 0 {
			return
		}
		retentionTask.RunInterval(retentionCtx, cfg.RetentionInterval)
	}()

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: api.Handler(),
	}

	go func() {
		log.Printf("listening on :%d", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("shutting down")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
