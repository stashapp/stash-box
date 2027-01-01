package logger

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sirupsen/logrus"
	"github.com/stashapp/stash-box/internal/config"
	"go.opentelemetry.io/contrib/bridges/otellogrus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// InitTelemetry configures tracing and optional application log export.
// Defer the returned function for normal shutdown. Logrus Fatal skips defers.
func InitTelemetry() func() {
	shutdown := initTelemetry()
	stop := sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdown(ctx); err != nil {
			log.Printf("Failed to shut down telemetry: %v", err)
		}
	})
	logrus.RegisterExitHandler(stop)
	return stop
}

func initTelemetry() func(context.Context) error {
	otelConfig := config.GetOTelConfig()
	if otelConfig == nil {
		return func(context.Context) error { return nil }
	}

	exporter, err := otlptrace.New(
		context.Background(),
		otlptracegrpc.NewClient(
			otlptracegrpc.WithInsecure(),
			otlptracegrpc.WithEndpoint(otelConfig.Endpoint),
		),
	)

	if err != nil {
		log.Fatal(err)
	}

	resources, err := resource.New(
		context.Background(),
		resource.WithAttributes(
			attribute.String("service.name", config.GetTitle()),
			attribute.String("library.language", "go"),
		),
	)
	if err != nil {
		log.Print("Could not set resources: ", err)
	}

	traces := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.TraceIDRatioBased(otelConfig.TraceRatio)),
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resources),
	)
	otel.SetTracerProvider(traces)
	logger.Infof("otel initialized with collector: %s, ratio: %f", otelConfig.Endpoint, otelConfig.TraceRatio)

	if !otelConfig.Logs {
		return traces.Shutdown
	}

	logExporter, err := otlploggrpc.New(context.Background(),
		otlploggrpc.WithInsecure(),
		otlploggrpc.WithEndpoint(otelConfig.Endpoint),
	)
	if err != nil {
		log.Printf("Could not initialize OTLP log export: %v", err)
		return traces.Shutdown
	}

	logs := sdklog.NewLoggerProvider(
		sdklog.WithResource(resources),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter,
			sdklog.WithMaxQueueSize(2048),
			sdklog.WithExportInterval(time.Second),
		)),
	)
	hook := otellogrus.NewHook("github.com/stashapp/stash-box/pkg/logger", otellogrus.WithLoggerProvider(logs))
	logger.AddHook(applicationHook{hook})
	return func(ctx context.Context) error {
		return errors.Join(logs.Shutdown(ctx), traces.Shutdown(ctx))
	}
}

// Only errors deliberately hidden from clients opt into exception export.
// Ordinary WithError calls may contain submitted values and remain local.
type internalError struct{ error }

// InternalError logs an unexpected failure to Logrus and the configured OTLP
// exporter. Never use it for request validation or credential errors.
func InternalError(entry *logrus.Entry, err error, message string) {
	entry.WithError(internalError{err}).Error(message)
}

type applicationHook struct{ logrus.Hook }

func (h applicationHook) Fire(entry *logrus.Entry) error {
	safe := *entry
	if safe.Context == nil {
		safe.Context = context.Background()
	}
	safe.Data = nil
	if len(entry.Data) > 0 {
		safe.Data = logrus.Fields{}
		for key, v := range entry.Data {
			switch key {
			case logrus.ErrorKey:
				if failure, ok := v.(internalError); ok {
					cause := failure.error
					for errors.Unwrap(cause) != nil {
						cause = errors.Unwrap(cause)
					}
					safe.Data["exception.message"] = failure.Error()
					safe.Data["exception.type"] = fmt.Sprintf("%T", cause)
					if db, ok := errors.AsType[*pgconn.PgError](failure.error); ok {
						safe.Data["db.response.status_code"] = db.SQLState()
					}
				}
			case "user.name", "graphql.operation.name", "graphql.field.name", "graphql.error.kind", "edit.id":
				safe.Data[key] = v
			}
		}
	}
	return h.Hook.Fire(&safe)
}
