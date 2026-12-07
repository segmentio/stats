# stats [![CircleCI](https://circleci.com/gh/segmentio/stats.svg?style=shield)](https://circleci.com/gh/segmentio/stats) [![Go Report Card](https://goreportcard.com/badge/github.com/segmentio/stats)](https://goreportcard.com/report/github.com/segmentio/stats) [![GoDoc](https://godoc.org/github.com/segmentio/stats?status.svg)](https://godoc.org/github.com/segmentio/stats)

A Go package for abstracting stats collection.

Installation
------------

```
go get github.com/segmentio/stats/v5
```

Migration to v4/v5
---------------

Version 4 of the stats package introduced a new way of producing metrics based
on defining struct types with tags on certain fields that define how to interpret
the values. This approach allows for much more efficient metric production as it
allows the program to do quick assignments and increments of the struct fields to
set the values to be reported, and submit them all with one call to the stats
engine, resulting in orders of magnitude faster metrics production. Here's an
example:
```go
type funcMetrics struct {
    calls struct {
        count int           `metric:"count" type:"counter"`
        time  time.Duration `metric:"time"  type:"histogram"`
    } `metric:"func.calls"`
}
```
```go
t := time.Now()
f()
callTime := time.Since(t)

m := &funcMetrics{}
m.calls.count = 1
m.calls.time = callTime

// Equivalent to:
//
//   stats.Incr("func.calls.count")
//   stats.Observe("func.calls.time", callTime)
//
stats.Report(m)
```
To avoid greatly increasing the complexity of the codebase some old APIs were
removed in favor of this new approach, other were transformed to provide more
flexibility and leverage new features.

The stats package used to only support float values. Metrics can now be of
various numeric types (see stats.MakeMeasure for a detailed description),
therefore functions like `stats.Add` now accept an `interface{}` value instead
of `float64`. `stats.ObserveDuration` was also removed since this new approach
makes it obsolete (durations can be passed to `stats.Observe` directly).

The `stats.Engine` type used to be configured through a configuration object
passed to its constructor function, and a few methods (like `Register`) were
exposed to mutate engine instances. This required synchronization in order to
be safe to modify an engine from multiple goroutines. We haven't had a use case
for modifying an engine after creating it so the constraint on being thread-safe
were lifted and the fields exposed on the `stats.Engine` struct type directly to
communicate that they are unsafe to modify concurrently. The helper methods
remain tho to make migration of existing code smoother.

Histogram buckets (mostly used for the prometheus client) are now defined by
default on the `stats.Buckets` global variable instead of within the engine.
This decoupling was made to avoid paying the cost of doing histogram bucket
lookups when producing metrics to backends that don't use them (like datadog
or influxdb for example).

The data model also changed a little. Handlers for metrics produced by an engine
now accept a list of measures instead of single metrics, each measure being made
of a name, a set of fields, and tags to apply to each of those fields. This
allows a more generic and more efficient approach to metric production, better
fits the influxdb data model, while still being compatible with other clients
(datadog, prometheus, ...). A single timeseries is usually identified by the
combination of the measure name, a field name and value, and the set of tags set
on that measure. Refer to each client for a details about how measures are
translated to individual metrics.

Note that no changes were made to the end metrics being produced by each
sub-package (httpstats, procstats, ...). This was important as we must keep
the behavior backward compatible since making changes here would implicitly
break dashboards or monitors set on the various metric collection systems that
this package supports, potentially causing production issues.

_If you find a bug or an API is not available anymore but deserves to be ported feel free to open an issue._

Quick Start
-----------

### Engine

A core concept of the `stats` package is the `Engine`. Every program importing
the package gets a default engine where all metrics produced are aggregated.
The program then has to instantiate clients that will consume from the engine
at regular time intervals and report the state of the engine to metrics
collection platforms.

```go
package main

import (
    "github.com/segmentio/stats/v5"
    "github.com/segmentio/stats/v5/datadog"
)

func main() {
    // Creates a new datadog client publishing metrics to localhost:8125
    dd := datadog.NewClient("localhost:8125")

    // Register the client so it receives metrics from the default engine.
    stats.Register(dd)

    // Flush the default stats engine on return to ensure all buffered
    // metrics are sent to the dogstatsd server.
    defer stats.Flush()

    // That's it! Metrics produced by the application will now be reported!
    // ...
}
```

## Supported Backends

The stats package supports multiple metric backends out of the box:

### OpenTelemetry (OTLP)

The [github.com/segmentio/stats/v5/otlp](https://pkg.go.dev/github.com/segmentio/stats/v5/otlp) package provides full OpenTelemetry Protocol (OTLP) support using the official OpenTelemetry SDK.

**Features:**

- gRPC and HTTP/Protobuf transports
- Full support for OTEL_* environment variables
- Automatic resource detection (cloud, Kubernetes, host, process)
- Production-ready with official OTel SDK exporters

```go
import (
    "context"
    "github.com/segmentio/stats/v5"
    "github.com/segmentio/stats/v5/otlp"
)

func main() {
    ctx := context.Background()

    // Using gRPC (recommended). Note the field is EndpointURL, not Endpoint,
    // and the value must include the scheme.
    handler, err := otlp.NewSDKHandler(ctx, otlp.SDKConfig{
        Protocol:    otlp.ProtocolGRPC,
        EndpointURL: "http://localhost:4317",
    })
    if err != nil {
        panic(err)
    }
    defer handler.Shutdown(ctx)

    stats.Register(handler)
    defer stats.Flush()

    // Or configure everything from environment variables (simplest). Note this
    // example changes two things relative to the one above: it moves the
    // configuration from in-code to env vars, AND it switches the transport
    // from gRPC to HTTP/protobuf.
    // export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
    // export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
    handler, err = otlp.NewSDKHandlerFromEnv(ctx)
}
```

See the [otlp package documentation](./otlp/README.md) for complete details.

### Datadog

The [github.com/segmentio/stats/v5/datadog](https://godoc.org/github.com/segmentio/stats/v5/datadog) package provides support for sending metrics to Datadog via DogStatsD protocol over UDP or Unix Domain Sockets.

```go
import "github.com/segmentio/stats/v5/datadog"

stats.Register(datadog.NewClient("localhost:8125"))
```

### Prometheus

The [github.com/segmentio/stats/v5/prometheus](https://godoc.org/github.com/segmentio/stats/v5/prometheus) package exposes an HTTP handler that serves metrics in Prometheus format.

Note that with Prometheus the metric server polls your client for changes —
metrics are pulled by the server, not pushed from the client. This is the
opposite of most other backends here (Datadog, InfluxDB, OTLP), where the
client pushes metrics to the server.

```go
import (
    "net/http"
    "github.com/segmentio/stats/v5/prometheus"
)

stats.Register(prometheus.DefaultHandler)
http.Handle("/metrics", prometheus.DefaultHandler)
```

To serve `/metrics` on its own port, and tag every series with the owning service
so a collector can name it, `StartExporter` registers the handler and runs the
server. It binds the listener before returning, so a bad address is an error:

```go
exp, err := prometheus.StartExporter(prometheus.ExporterConfig{
    Addr:    ":9102",
    AppName: "my-service", // adds appName="my-service" to the engine's tags
})
if err != nil { ... }
defer exp.Shutdown(ctx)
```

The tag is added to the engine, so every handler on it gets it: a service that also
sends to Datadog starts sending `appName` there too. To avoid that, create the
engine with `stats.NewEngine(..., stats.T("appName", "my-service"))` and leave
`AppName` empty. A collector that reads `service` before `appName` names a series
after its `service` tag when it has one, so `appName` does not fix those.

Call it before deriving engines with `WithTags` or `WithPrefix`, which inherit the
tags the engine has at that moment.

`StartExporter` always starts its own listener. If the service already runs an HTTP
server, skip it: register `prometheus.DefaultHandler` (or your own `Handler`) with
`stats.Register` and mount it on your existing mux, as in the first example.

`Handler` has no `NewHandler` constructor; `DefaultHandler` is a ready-to-use zero-config
instance. Construct your own `&prometheus.Handler{}` literal instead if you need to set
`TrimPrefix`, `MetricTimeout`, or `Buckets`.

Counters are published with a `_total` suffix, and the handler leaves timestamps
off so the scraper assigns scrape time.

Histograms need bucket boundaries. Register them with `Engine.SetBuckets`, which
takes the same name you pass to `Observe` and derives the registry key from the
engine's own prefix:

```go
engine := stats.NewEngine("app", prometheus.DefaultHandler)
engine.SetBuckets("request.latency", 0.005, 0.01, 0.025, 0.05, 0.1, 0.5, 1)
engine.Observe("request.latency", elapsed)
```

The key is the engine's prefix joined to the name, so name the metric relative
to the engine you call it on. An ancestor can register for a sub-engine by
naming the path to it, which lets one `init` function cover a whole tree:

```go
engine.SetBuckets("db.request.latency", 0.01, 0.05, 0.25)
engine.WithPrefix("db").Observe("request.latency", elapsed)
```

Buckets are not inherited — a sub-engine resolves only what was registered for
its own prefix — and a `Handler` holding its own non-nil `Buckets` never reads
the global registry, so `SetBuckets` has no effect on it.

Histograms with nothing registered fall back to `prometheus.DefaultBuckets`,
which suits latencies measured in seconds — a floor that keeps percentiles
computable, not a substitute for picking boundaries where accuracy matters.

### InfluxDB

The [github.com/segmentio/stats/v5/influxdb](https://godoc.org/github.com/segmentio/stats/v5/influxdb) package sends metrics to InfluxDB using the line protocol over HTTP.

```go
import "github.com/segmentio/stats/v5/influxdb"

stats.Register(influxdb.NewClient("http://localhost:8086"))
```

### Metrics

- [Gauges](https://godoc.org/github.com/segmentio/stats#Gauge)
- [Counters](https://godoc.org/github.com/segmentio/stats#Counter)
- [Histograms](https://godoc.org/github.com/segmentio/stats#Histogram)
- [Timers](https://godoc.org/github.com/segmentio/stats#Timer)

```go
package main

import (
    "github.com/segmentio/stats/v5"
    "github.com/segmentio/stats/v5/datadog"
)

func main() {
    stats.Register(datadog.NewClient("localhost:8125"))
    defer stats.Flush()

    // Increment counters.
    stats.Incr("user.login")
    defer stats.Incr("user.logout")

    // Set a tag on a counter increment.
    stats.Incr("user.login", stats.Tag{"user", "luke"})

    // ...
}
```

### Flushing Metrics

Metrics are stored in a buffer, which will be flushed when it reaches its
capacity. _For most use-cases, you do not need to explicitly send out metrics._

If you're producing metrics only very infrequently, you may have metrics that
stay in the buffer and never get sent out. In that case, you can manually
trigger stats flushes like so:

```go
func main() {
    stats.Register(datadog.NewClient("localhost:8125"))
    defer stats.Flush()

    // Force a metrics flush every second
    go func() {
      for range time.Tick(time.Second) {
        stats.Flush()
      }
    }()

    // ...
}
```

### Troubleshooting

Use the `debugstats` package to print all stats to the console.

```go
handler := &debugstats.Client{Dst: os.Stdout}
// to use as a standalone engine:
engine := stats.NewEngine("engine-name", handler)
engine.Incr("server.start")
// or, register on the default stats engine:
stats.Register(handler)

// Sample output:
// server.start:1|c
```

You can use the `Grep` property to filter the printed metrics for only ones you
care about:

```go
handler := debugstats.Client{Dst: os.Stdout, Grep: regexp.MustCompile("server.start")}
```

Monitoring
----------

### Processes

> 🚧 Go metrics reported with the `procstats` package were previously tagged with a
> `version` label that reported the Go runtime version. This label was renamed to
> `go_version` in v4.6.0.

The
[github.com/segmentio/stats/v5/procstats](https://godoc.org/github.com/segmentio/stats/v5/procstats)
package exposes an API for creating a statistics collector on local processes.
Statistics are collected for the current process and metrics including Goroutine
count and memory usage are reported.

Here's an example of how to use the collector:

```go
package main

import (
    "github.com/segmentio/stats/v5/datadog"
    "github.com/segmentio/stats/v5/procstats"
)


func main() {
     stats.Register(datadog.NewClient("localhost:8125"))
     defer stats.Flush()

    // Start a new collector for the current process, reporting Go metrics.
    c := procstats.StartCollector(procstats.NewGoMetrics())

    // Gracefully stops stats collection.
    defer c.Close()

    // ...
}
```

One can also collect additional statistics on resource delays, such as
CPU delays, block I/O delays, and paging/swapping delays.  This capability
is currently only available on Linux, and can be optionally enabled as follows:

```
func main() {
    // As above...

    // Start a new collector for the current process, reporting Go metrics.
    c := procstats.StartCollector(procstats.NewDelayMetrics())
    defer c.Close()
}
```

### HTTP Servers

The [github.com/segmentio/stats/v5/httpstats](https://godoc.org/github.com/segmentio/stats/v5/httpstats)
package exposes a decorator of `http.Handler` that automatically adds metric
collection to a HTTP handler, reporting things like request processing time,
error counters, header and body sizes...

Here's an example of how to use the decorator:

```go
package main

import (
    "net/http"

    "github.com/segmentio/stats/v5/datadog"
    "github.com/segmentio/stats/v5/httpstats"
)

func main() {
     stats.Register(datadog.NewClient("localhost:8125"))
     defer stats.Flush()

    // ...

    http.ListenAndServe(":8080", httpstats.NewHandler(
        http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
            // This HTTP handler is automatically reporting metrics for all
            // requests it handles.
            // ...
        }),
    ))
}
```

### HTTP Clients

The [github.com/segmentio/stats/v5/httpstats](https://godoc.org/github.com/segmentio/stats/v5/httpstats)
package exposes a decorator of `http.RoundTripper` which collects and reports
metrics for client requests the same way it's done on the server side.

Here's an example of how to use the decorator:

```go
package main

import (
    "net/http"

    "github.com/segmentio/stats/v5/datadog"
    "github.com/segmentio/stats/v5/httpstats"
)

func main() {
     stats.Register(datadog.NewClient("localhost:8125"))
     defer stats.Flush()

    // Make a new HTTP client with a transport that will report HTTP metrics,
    // set the engine to nil to use the default.
    httpc := &http.Client{
        Transport: httpstats.NewTransport(
            &http.Transport{},
        ),
    }

    // ...
}
```

You can also modify the default HTTP client to automatically get metrics for all
packages using it, this is very convenient to get insights into dependencies.

```go
package main

import (
    "net/http"

    "github.com/segmentio/stats/v5/datadog"
    "github.com/segmentio/stats/v5/httpstats"
)

func main() {
     stats.Register(datadog.NewClient("localhost:8125"))
     defer stats.Flush()

    // Wraps the default HTTP client's transport.
    http.DefaultClient.Transport = httpstats.NewTransport(http.DefaultClient.Transport)

    // ...
}
```

### Addendum

By default, the stats library will report the running go version when you
invoke NewEngine() as a metric:

- `go_version` with value 1 and a `tag` set to the current version.
- `stats_version` with value ` and a `tag` set to the tag value of
  segmentio/stats.

Set `STATS_DISABLE_GO_VERSION_REPORTING` to `true` in your environment, or set
`stats.GoVersionReportingEnabled` to `false` before collecting any metrics, to
disable this behavior.
