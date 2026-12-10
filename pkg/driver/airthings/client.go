package airthings

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/api"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/config"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/local"
	"github.com/smart-core-os/sc-bos/pkg/proto/healthpb"
	"github.com/smart-core-os/sc-bos/pkg/util/chans"
)

func (d *Driver) listLocations(ctx context.Context) (api.GetLocationsResponse, error) {
	url := d.cfg.URL("/v1/locations")
	var locations api.GetLocationsResponse
	err := d.get(ctx, url, &locations)
	if err != nil {
		return locations, fmt.Errorf("list locations %w", err)
	}
	return locations, nil
}

// loadLocations returns the account's locations, listing them the first time it's called.
// A failed list isn't remembered, so the next call tries again.
func (d *Driver) loadLocations(ctx context.Context) (api.GetLocationsResponse, error) {
	d.locationsMu.Lock()
	defer d.locationsMu.Unlock()
	if d.locationsLoaded {
		return d.locations, nil
	}
	locations, err := d.listLocations(ctx)
	if err != nil {
		return api.GetLocationsResponse{}, err
	}
	d.locations, d.locationsLoaded = locations, true
	return locations, nil
}

func (d *Driver) hydrateLocation(ctx context.Context, location config.Location) (config.Location, error) {
	if location.ID != "" {
		return location, nil
	}
	if location.Name == "" {
		return location, fmt.Errorf("one of ID or Name must be set")
	}

	locations, err := d.loadLocations(ctx)
	if err != nil {
		return location, err
	}

	clean := func(s string) string {
		return strings.TrimSpace(strings.ToLower(s))
	}
	cn := clean(location.Name)
	for _, l := range locations.GetLocations() {
		if clean(l.Name) == cn {
			location.ID = l.Id
			break
		}
	}

	return location, nil
}

// pollLocationsLatestSamples polls the latest samples for the given location.
// Results will be placed into dst.
// API failures are reported on checks, the health checks of the location's devices, and retried at the poll interval.
func (d *Driver) pollLocationLatestSamples(ctx context.Context, location config.Location, dst *local.Location, checks []*healthpb.FaultCheck) error {
	delay := location.Poll.Or(config.DefaultPoll)
	ticker := time.NewTicker(delay)
	defer ticker.Stop()
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			return nil
		}
	}

	// A location configured by name needs the API to find its ID: keep trying until it answers.
	for {
		resolved, err := d.hydrateLocation(ctx, location)
		if err == nil {
			location = resolved
			break
		}
		if ctx.Err() != nil {
			return ctx.Err() // stopping isn't a device fault
		}
		err = fmt.Errorf("hydrate location %w", err)
		d.logger.Warn("can't find location ID, will retry", zap.String("location.name", location.Name), zap.Error(err))
		markChecks(checks, err)
		if err := wait(); err != nil {
			return err
		}
	}
	if location.ID == "" {
		err := fmt.Errorf("location %q not found", location.Name)
		markChecks(checks, err)
		return err
	}
	url := d.cfg.URL("/v1/locations/%v/latest-samples", location.ID)

	for {
		var samples api.GetLocationSamplesResponseEnriched
		err := d.get(ctx, url, &samples)
		switch {
		case ctx.Err() != nil:
			return ctx.Err() // stopping isn't a device fault
		case err != nil:
			d.Logger.Warn("get location samples failed",
				zap.String("location.id", location.ID), zap.String("location.name", location.Name), zap.Error(err))
			markChecks(checks, fmt.Errorf("get location samples %w", err))
		default:
			markChecks(checks, nil)
			c := dst.UpdateLatestSamples(samples)
			// ensure backpressure
			if _, err := chans.RecvContext(ctx, c); err != nil {
				return err
			}
		}

		if err := wait(); err != nil {
			return err
		}
	}
}

// markChecks marks each check failed with err, or running if err is nil.
func markChecks(checks []*healthpb.FaultCheck, err error) {
	for _, c := range checks {
		if err != nil {
			c.MarkFailed(err)
		} else {
			c.MarkRunning()
		}
	}
}

func (d *Driver) get(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create request %w", err)
	}
	req.Header.Set("Accept", "application/json")
	res, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("do get %w", err)
	}

	defer res.Body.Close()
	if res.StatusCode >= 300 {
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return fmt.Errorf("bad response %v %v, failed to read body %v", res.StatusCode, res.Status, err)
		}
		return fmt.Errorf("bad response %v %v\n%v", res.StatusCode, res.Status, string(body))
	}
	return json.NewDecoder(res.Body).Decode(v)
}
