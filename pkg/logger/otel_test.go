package logger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	collector "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/grpc"

	"github.com/stashapp/stash-box/internal/config"
)

type logReceiver struct {
	collector.UnimplementedLogsServiceServer
	requests chan *collector.ExportLogsServiceRequest
}

func (r *logReceiver) Export(_ context.Context, req *collector.ExportLogsServiceRequest) (*collector.ExportLogsServiceResponse, error) {
	r.requests <- req
	return &collector.ExportLogsServiceResponse{}, nil
}

func setupTelemetry(t *testing.T, settings config.OTelConfig) *bytes.Buffer {
	t.Helper()
	original, title, oldLogger, provider := config.C.OTel, config.C.Title, logger, otel.GetTracerProvider()
	t.Cleanup(func() {
		config.C.OTel, config.C.Title, logger = original, title, oldLogger
		otel.SetTracerProvider(provider)
	})
	config.C.OTel.OTelConfig = settings
	config.C.Title = "test-box"
	output := new(bytes.Buffer)
	logger = logrus.New()
	logger.SetOutput(output)
	return output
}

func TestLogExportRequiresOptInAndEndpoint(t *testing.T) {
	for _, settings := range []config.OTelConfig{{Logs: true}, {Endpoint: "127.0.0.1:4317"}} {
		setupTelemetry(t, settings)
		shutdown := initTelemetry()
		require.Empty(t, logger.Hooks)
		require.NoError(t, shutdown(t.Context()))
	}
}

func startLogReceiver(t *testing.T) (string, *logReceiver) {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	receiver := &logReceiver{requests: make(chan *collector.ExportLogsServiceRequest, 2)}
	server := grpc.NewServer()
	collector.RegisterLogsServiceServer(server, receiver)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String(), receiver
}

func TestFatalFlushesTelemetry(t *testing.T) {
	const endpointEnv = "STASH_BOX_TEST_FATAL_ENDPOINT"
	if endpoint := os.Getenv(endpointEnv); endpoint != "" {
		setupTelemetry(t, config.OTelConfig{Endpoint: endpoint, Logs: true})
		shutdown := InitTelemetry()
		defer shutdown()
		WithContext(t.Context()).Fatal("Database migration failed")
		return
	}

	endpoint, receiver := startLogReceiver(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFatalFlushesTelemetry$")
	cmd.Env = append(os.Environ(), endpointEnv+"="+endpoint)
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr, "%s", output)
	require.Equal(t, 1, exitErr.ExitCode(), "%s", output)
	require.Len(t, receiver.requests, 1, "%s", output)
	req := <-receiver.requests
	records := req.ResourceLogs[0].ScopeLogs[0].LogRecords
	require.Len(t, records, 1)
	require.Equal(t, logs.SeverityNumber_SEVERITY_NUMBER_FATAL, records[0].SeverityNumber)
	require.Equal(t, "Database migration failed", records[0].Body.GetStringValue())
}

func TestOTLPLogExport(t *testing.T) {
	endpoint, receiver := startLogReceiver(t)
	output := setupTelemetry(t, config.OTelConfig{Endpoint: endpoint, Logs: true, TraceRatio: 0})
	shutdown := initTelemetry()
	ctx, span := otel.Tracer("test").Start(t.Context(), "query")
	require.False(t, span.SpanContext().IsSampled())
	WithContext(ctx).WithFields(logrus.Fields{
		"user.name": "alice", "graphql.operation.name": "Browse",
		"graphql.field.name": "queryScenes", "api_key": "secret key",
	}).WithError(errors.New("secret variable")).Error("GraphQL error")
	span.End()
	logger.Debug("below configured level")
	logger.Info("background message")
	flushCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, shutdown(flushCtx))
	require.Contains(t, output.String(), "secret variable")

	var records []*logs.LogRecord
	for len(receiver.requests) > 0 {
		req := <-receiver.requests
		require.NotContains(t, req.String(), "secret")
		for _, resource := range req.ResourceLogs {
			require.Equal(t, "test-box", attr(resource.Resource.Attributes, "service.name").GetStringValue())
			for _, scope := range resource.ScopeLogs {
				records = append(records, scope.LogRecords...)
			}
		}
	}
	require.Len(t, records, 2)
	first := records[0]
	require.Equal(t, "GraphQL error", first.Body.GetStringValue())
	require.Equal(t, logs.SeverityNumber_SEVERITY_NUMBER_ERROR, first.SeverityNumber)
	require.Equal(t, "alice", attr(first.Attributes, "user.name").GetStringValue())
	require.Equal(t, "Browse", attr(first.Attributes, "graphql.operation.name").GetStringValue())
	require.Equal(t, "queryScenes", attr(first.Attributes, "graphql.field.name").GetStringValue())
	traceID, spanID := span.SpanContext().TraceID(), span.SpanContext().SpanID()
	require.Equal(t, traceID[:], first.TraceId)
	require.Equal(t, spanID[:], first.SpanId)
	require.Equal(t, "background message", records[1].Body.GetStringValue())
}

func attr(attrs []*common.KeyValue, key string) *common.AnyValue {
	for _, a := range attrs {
		if a.Key == key {
			return a.Value
		}
	}
	return nil
}

func TestOTLPInternalError(t *testing.T) {
	endpoint, receiver := startLogReceiver(t)
	output := setupTelemetry(t, config.OTelConfig{Endpoint: endpoint, Logs: true})
	shutdown := initTelemetry()
	ctx, span := otel.Tracer("test").Start(t.Context(), "mutation")
	cause := fmt.Errorf("applying edit: %w", &pgconn.PgError{Severity: "ERROR", Message: "foreign key violation", Code: "23503"})
	entry := WithContext(ctx).WithFields(logrus.Fields{"graphql.error.kind": "internal", "edit.id": "test-edit", "password": "secret"})
	InternalError(entry, cause, "Edit application failed")
	span.End()
	require.NoError(t, shutdown(t.Context()))
	require.Contains(t, output.String(), cause.Error())
	require.Len(t, receiver.requests, 1)
	req := <-receiver.requests
	require.NotContains(t, req.String(), "secret")
	records := req.ResourceLogs[0].ScopeLogs[0].LogRecords
	require.Len(t, records, 1)
	r := records[0]
	require.Equal(t, logs.SeverityNumber_SEVERITY_NUMBER_ERROR, r.SeverityNumber)
	require.Equal(t, cause.Error(), attr(r.Attributes, "exception.message").GetStringValue())
	require.Equal(t, "*pgconn.PgError", attr(r.Attributes, "exception.type").GetStringValue())
	require.Equal(t, "23503", attr(r.Attributes, "db.response.status_code").GetStringValue())
	require.Equal(t, "internal", attr(r.Attributes, "graphql.error.kind").GetStringValue())
	require.Equal(t, "test-edit", attr(r.Attributes, "edit.id").GetStringValue())
	traceID, spanID := span.SpanContext().TraceID(), span.SpanContext().SpanID()
	require.Equal(t, traceID[:], r.TraceId)
	require.Equal(t, spanID[:], r.SpanId)
}
