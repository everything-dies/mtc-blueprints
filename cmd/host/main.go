package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/everything-dies/mechanization-takes-command/platform/host"
	"github.com/everything-dies/mechanization-takes-command/platform/postgres"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/service"
	"github.com/everything-dies/mtc-blueprints/store/migrations"
	mtcguard "github.com/everything-dies/mtc-guard"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	settings, err := host.FromEnv()
	if err == nil {
		var dbPool atomic.Pointer[pgxpool.Pool]
		guard := mtcguard.New(mtcguard.Config{
			InitialLimit:   64,
			MinLimit:       8,
			MaxLimit:       256,
			BusyThreshold:  0.50,
			MaxTenantShare: 0.40,
			PoolSaturation: func() float64 {
				pool := dbPool.Load()
				if pool == nil {
					return 0
				}
				stat := pool.Stat()
				if stat.MaxConns() == 0 {
					return 0
				}
				return float64(stat.AcquiredConns()) / float64(stat.MaxConns())
			},
		})
		settings.OnPool = func(pool *pgxpool.Pool) { dbPool.Store(pool) }
		settings.RegisterMetrics = func(meter metric.Meter) (func(context.Context) error, error) {
			reg, regErr := guard.RegisterMetrics(meter)
			if regErr != nil || reg == nil {
				return nil, regErr
			}
			return func(context.Context) error { return reg.Unregister() }, nil
		}
		settings.WrapHandler = func(next http.Handler) http.Handler {
			return guard.Wrap(next)
		}

		err = host.Run(
			ctx,
			settings,
			service.NewServiceWithServices,
			service.OutboxPolicies(),
			app.ConfiguredServices,
			postgres.WithMigrations(migrations.Files),
		)
	}

	if err != nil {
		slog.Error("host stopped", "error", err)
		return err
	}
	return nil
}
