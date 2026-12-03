package airthings

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/smart-core-os/sc-bos/pkg/driver"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/config"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/local"
	"github.com/smart-core-os/sc-bos/pkg/proto/healthpb"
	"github.com/smart-core-os/sc-bos/pkg/util/jsontypes"
)

// The AirThings API failing to list locations must not stop the driver: the failure is reported against the
// location's devices, and once the API answers, the location is found by name and polled without a restart.
func TestPollLocationLatestSamples_listLocationsFailsThenRecovers(t *testing.T) {
	var listCalls, sampleCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/locations":
			if listCalls.Add(1) <= 2 {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, `{"locations":[{"id":"loc-1","name":"Enterprise Wharf","labels":{}}]}`)
		case "/v1/locations/loc-1/latest-samples":
			sampleCalls.Add(1)
			_, _ = io.WriteString(w, `{"devices":[],"id":"loc-1","name":"Enterprise Wharf"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	var mu sync.Mutex
	var normalities []healthpb.HealthCheck_Normality
	reg := healthpb.NewRegistry(healthpb.WithOnCheckUpdate(func(_ string, c *healthpb.HealthCheck) {
		mu.Lock()
		defer mu.Unlock()
		if n := c.GetNormality(); len(normalities) == 0 || normalities[len(normalities)-1] != n {
			normalities = append(normalities, n)
		}
	}))
	check, err := reg.ForOwner("airthings").NewFaultCheck("dev", &healthpb.HealthCheck{Id: "setup"})
	if err != nil {
		t.Fatal(err)
	}

	d := &Driver{
		Services: driver.Services{Logger: zap.NewNop()},
		cfg:      config.Root{BaseURL: srv.URL},
		client:   srv.Client(),
		logger:   zap.NewNop(),
	}
	location := config.Location{Name: " enterprise wharf ", Poll: &jsontypes.Duration{Duration: 10 * time.Millisecond}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- d.pollLocationLatestSamples(ctx, location, local.NewLocation(), []*healthpb.FaultCheck{check})
	}()

	deadline := time.Now().Add(5 * time.Second)
	for sampleCalls.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("location samples weren't polled: %d list calls, %d sample calls", listCalls.Load(), sampleCalls.Load())
		}
		select {
		case err := <-done:
			t.Fatalf("polling stopped: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("polling returned %v, want context.Canceled", err)
	}

	if got := listCalls.Load(); got != 3 {
		t.Errorf("listed locations %d times, want 3 (twice failing, then once)", got)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []healthpb.HealthCheck_Normality{healthpb.HealthCheck_ABNORMAL, healthpb.HealthCheck_NORMAL}
	if len(normalities) != len(want) || normalities[0] != want[0] || normalities[1] != want[1] {
		t.Errorf("device check normality went %v, want %v", normalities, want)
	}
}
