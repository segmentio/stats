package prometheus_test

import (
	"context"
	"log"
	"time"

	"github.com/segmentio/stats/v5"
	"github.com/segmentio/stats/v5/prometheus"
)

func ExampleStartExporter() {
	// A collector that names the owning service from a tag needs it on every series.
	// Set it on the engine before the exporter starts.
	stats.DefaultEngine.Tags = stats.SortTags(append(stats.DefaultEngine.Tags, stats.T("appName", "my-service")))

	exp, err := prometheus.StartExporter(prometheus.ExporterConfig{
		Addr: ":9102",
	})
	if err != nil {
		log.Fatal(err)
	}

	// Log a server that stops on its own, since nothing else reports it.
	go func() {
		<-exp.Done()
		if err := exp.Err(); err != nil {
			log.Printf("metrics server stopped: %v", err)
		}
	}()

	// On exit, give in-flight scrapes a moment to finish.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exp.Shutdown(ctx)
}
