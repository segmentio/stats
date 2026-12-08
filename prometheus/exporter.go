package prometheus

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/segmentio/stats/v5"
)

// Defaults for the metrics server's timeouts, used when the matching
// ExporterConfig field is zero.
const (
	DefaultReadHeaderTimeout = 10 * time.Second
	DefaultWriteTimeout      = 30 * time.Second
	DefaultIdleTimeout       = 60 * time.Second
)

// ExporterConfig configures StartExporter.
type ExporterConfig struct {
	// Addr is the listen address of the metrics server, for example ":9102".
	// It is required.
	Addr string

	// Engine is the engine the handler is registered on. The default is
	// stats.DefaultEngine.
	Engine *stats.Engine

	// Handler serves the metrics. The default is a new Handler using
	// MetricTimeout.
	Handler *Handler

	// MetricTimeout is how long a series is exposed after its last update.
	// It is ignored when Handler is set.
	MetricTimeout time.Duration

	// ReadHeaderTimeout bounds reading request headers. The default is DefaultReadHeaderTimeout.
	ReadHeaderTimeout time.Duration

	// WriteTimeout bounds writing a response, so a slow reader of /metrics
	// cannot hold a connection open. The default is DefaultWriteTimeout.
	WriteTimeout time.Duration

	// IdleTimeout bounds how long an idle keep-alive connection is kept. The
	// default is DefaultIdleTimeout.
	IdleTimeout time.Duration
}

// Exporter is a running metrics server started by StartExporter.
type Exporter struct {
	// Handler is the handler registered on the engine.
	Handler *Handler

	server   *http.Server
	addr     net.Addr
	listener net.Listener
	done     chan struct{}
	err      error // set before done is closed
}

// StartExporter serves the engine's metrics at /metrics on cfg.Addr, in
// addition to any handler already registered on the engine, which keeps running
// unchanged.
//
// It registers the handler on the engine and leaves the engine's tags alone. A
// collector that names the owning service from a tag (o11y-prom-metric-collector
// reads "service", then "appName") needs that tag on the series, so set it when the
// engine is created, with stats.NewEngine(..., stats.T("appName", name)), or on
// stats.DefaultEngine.Tags before the engine is used. Tags reach every handler on
// the engine, a Datadog one included. A series that also carries a "service" tag is
// named after it, whatever appName says.
//
// The registration is not synchronized with the engine's readers, so call it before
// the engine is used from other goroutines. Every call registers its handler again,
// so a handler shared between calls receives each measure more than once.
//
// It returns once the listener is bound, so a bad address is an error here rather
// than a log line later. If the server stops on its own later, Done is closed and
// Err returns the cause.
func StartExporter(cfg ExporterConfig) (*Exporter, error) {
	if cfg.Addr == "" {
		return nil, errors.New("prometheus: ExporterConfig.Addr is required")
	}

	engine := cfg.Engine
	if engine == nil {
		engine = stats.DefaultEngine
	}

	handler := cfg.Handler
	if handler == nil {
		handler = &Handler{MetricTimeout: cfg.MetricTimeout}
	}

	readHeaderTimeout := cmp.Or(cfg.ReadHeaderTimeout, DefaultReadHeaderTimeout)
	writeTimeout := cmp.Or(cfg.WriteTimeout, DefaultWriteTimeout)
	idleTimeout := cmp.Or(cfg.IdleTimeout, DefaultIdleTimeout)

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("prometheus: listen on %q: %w", cfg.Addr, err)
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", handler)

	e := &Exporter{
		Handler: handler,
		server: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: readHeaderTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
		addr:     ln.Addr(),
		listener: ln,
		done:     make(chan struct{}),
	}

	engine.Register(handler)

	go func() {
		defer close(e.done)
		if err := e.server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			e.err = err
		}
	}()

	return e, nil
}

// Addr returns the address the server is listening on.
func (e *Exporter) Addr() net.Addr { return e.addr }

// Done is closed when the server has stopped, either through Shutdown or because
// it failed.
func (e *Exporter) Done() <-chan struct{} { return e.done }

// Err returns the error that stopped the server, or nil if it was shut down
// normally or is still running. It is only meaningful once Done is closed.
func (e *Exporter) Err() error {
	select {
	case <-e.done:
		return e.err
	default:
		return nil
	}
}

// Shutdown stops the server, waiting for in-flight scrapes until ctx is done, then
// closing any connection still open. It returns the error that stopped the server
// early if there was one, otherwise the error from shutting it down (ctx's, when it
// expired). Calling it again is safe. The handler stays registered on the engine.
func (e *Exporter) Shutdown(ctx context.Context) error {
	err := e.server.Shutdown(ctx)
	if err != nil {
		e.server.Close() // ctx expired with scrapes in flight: do not leave them open
	}
	<-e.done
	// A serve failure is the cause of the stop, so report it ahead of the
	// shutdown's own error (an expired ctx, for one).
	if e.err != nil {
		return e.err
	}
	return err
}
