package prometheus_test

import (
	"context"
	"log"
	"time"

	"github.com/segmentio/stats/v5/prometheus"
)

func ExampleStartExporter() {
	exp, err := prometheus.StartExporter(prometheus.ExporterConfig{
		Addr:    ":9102",
		AppName: "my-service",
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
