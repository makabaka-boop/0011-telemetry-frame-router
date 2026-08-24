package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"telemetry-frame-router/internal/alert"
	"telemetry-frame-router/internal/config"
	"telemetry-frame-router/internal/db"
	"telemetry-frame-router/internal/device"
	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/history"
	"telemetry-frame-router/internal/httpapi"
	"telemetry-frame-router/internal/idempotency"
	"telemetry-frame-router/internal/importer"
	"telemetry-frame-router/internal/ingest"
	"telemetry-frame-router/internal/job"
	"telemetry-frame-router/internal/outbox"
	"telemetry-frame-router/internal/point"
	"telemetry-frame-router/internal/record"
	"telemetry-frame-router/internal/route"
	"telemetry-frame-router/internal/stats"
	"telemetry-frame-router/internal/tcp"
	"telemetry-frame-router/internal/ws"
)

func main() {
	cfg := config.Load()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	database, err := db.New(ctx, cfg.DBURL)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	defer database.Close()

	if err := database.Migrate(ctx); err != nil {
		log.Fatalf("db migrate: %v", err)
	}

	devices := device.NewService(database.Pool)
	points := point.NewService(database.Pool)
	routes := route.NewService(database.Pool)
	records := record.NewService(database.Pool)
	drops := droplog.NewService(database.Pool)
	hist := history.NewService(database.Pool)
	dedup := idempotency.NewService(database.Pool)

	// First-expansion services.
	alertSvc := alert.NewService(database.Pool)
	outboxSvc := outbox.NewService(database.Pool)
	statsSvc := stats.NewService(database.Pool)
	importSvc := importer.NewService(database.Pool)
	hub := ws.NewHub()

	// Wire the outbox publisher into the alert engine so alert and recovery
	// events are persisted and delivered downstream.
	alertSvc.SetEmitter(outboxSvc)

	ing := ingest.NewService(database.Pool, devices, points, routes, dedup, drops)
	ing.SetAlert(alertSvc)
	ing.SetOutbox(outboxSvc)
	ing.SetStats(statsSvc)
	ing.SetBroadcaster(hub)

	handlers := httpapi.NewHandlers(devices, points, routes, records, drops, hist, ing).
		WithExpansion(statsSvc, alertSvc, outboxSvc, importSvc, hub)
	router := httpapi.NewRouter(handlers, cfg.StaticDir)

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: router,
	}

	go func() {
		log.Printf("http listening on %s", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	tcpServer := tcp.NewServer(cfg.TCPAddr, ing)
	go func() {
		if err := tcpServer.Run(ctx); err != nil {
			log.Printf("tcp server: %v", err)
		}
	}()

	// Background outbox delivery worker.
	outboxWorker := outbox.NewWorker(outboxSvc, 2*time.Second)
	go outboxWorker.Run(ctx)

	// Periodic maintenance scheduler: drop summary, outbox cleanup, online
	// status recompute.
	scheduler := job.NewScheduler(job.Dependencies{
		Pool: database.Pool,
		DropSummarize: func(c context.Context) error {
			items, err := drops.SummarizeRecent(c, time.Now().UTC().Add(-time.Hour))
			if err != nil {
				return err
			}
			for _, rc := range items {
				log.Printf("drop summary: reason=%s count=%d", rc.Reason, rc.Count)
			}
			return nil
		},
		OutboxCleanup: func(c context.Context) error {
			n, err := outboxSvc.CleanupExpired(c, time.Now().UTC().Add(-24*time.Hour))
			if err != nil {
				return err
			}
			if n > 0 {
				log.Printf("outbox cleanup: removed %d expired events", n)
			}
			return nil
		},
		OnlineRecompute: func(c context.Context) (int64, error) {
			n, err := statsSvc.RecomputeOnline(c, 5*time.Minute)
			if err != nil {
				return 0, err
			}
			if n > 0 {
				log.Printf("online recompute: %d devices marked offline", n)
			}
			return n, nil
		},
	}, time.Minute)
	go scheduler.Run(ctx)

	<-ctx.Done()
	log.Println("shutting down")

	hub.Close()
	outboxWorker.Stop()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Println("bye")
}
