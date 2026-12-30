// Package airthings integrates AirThings devices into Smart Core.
// AirThings manufacture sensors, typically air quality sensors, that connect directly to their cloud.
// The cloud API provides access to various information about the devices and sites.
// The primary api used by this driver is the "location latest samples" api.
// See https://developer.airthings.com/api-docs#tag/Locations/paths/~1v1~1locations~1%7BlocationId%7D~1latest-samples/get
//
// The driver pulls all data into a local model, then translates that local model into Smart Core traits.
// Package [local] defines the local model.
// The code that pulls the data from the AirThings cloud API into local is in [client.go].
// The supported traits are defined in [traits.go].
package airthings

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/smart-core-os/sc-bos/pkg/block"
	"github.com/smart-core-os/sc-bos/pkg/driver"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/api"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/config"
	"github.com/smart-core-os/sc-bos/pkg/driver/airthings/local"
	"github.com/smart-core-os/sc-bos/pkg/node"
	"github.com/smart-core-os/sc-bos/pkg/proto/healthpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/metadatapb"
	"github.com/smart-core-os/sc-bos/pkg/task/service"
)

const DriverName = "airthings"

var Factory driver.Factory = factory{}

type factory struct{}

func (f factory) New(services driver.Services) service.Lifecycle {

	d := &Driver{
		Services:  services,
		announcer: node.NewReplaceAnnouncer(services.Node),
		logger:    services.Logger.Named(DriverName),
	}
	d.Service = service.New(service.MonoApply(d.applyConfig))
	return d
}

func (factory) ConfigBlocks() []block.Block {
	return config.Blocks
}

type Driver struct {
	*service.Service[config.Root]
	driver.Services
	announcer *node.ReplaceAnnouncer

	cfg    config.Root
	client *http.Client

	locationsMu     sync.Mutex
	locationsLoaded bool
	locations       api.GetLocationsResponse
	// deviceChecks are the devices' setup health checks by device name. They outlive a config change, so they're
	// created once.
	deviceChecks map[string]*healthpb.FaultCheck
	logger       *zap.Logger
}

func (d *Driver) applyConfig(ctx context.Context, cfg config.Root) error {
	announcer := d.announcer.Replace(ctx)
	d.locationsMu.Lock()
	d.locationsLoaded, d.locations = false, api.GetLocationsResponse{}
	d.locationsMu.Unlock()
	d.cfg = cfg

	ccConfig, err := d.cfg.Auth.ClientCredentialsConfig()
	if err != nil {
		return err
	}
	d.client = ccConfig.Client(ctx)

	grp, ctx := errgroup.WithContext(ctx)
	for _, location := range cfg.Locations {
		ll := local.NewLocation()
		var checks []*healthpb.FaultCheck
		for _, device := range location.Devices {
			n := device.Name
			announcer.Announce(n, node.HasMetadata(device.Metadata), node.HasDeviceType(metadatapb.Metadata_DEVICE))
			if fc := d.deviceCheck(n); fc != nil {
				checks = append(checks, fc)
			}
			err = d.announceDevice(ctx, announcer, device, ll)
			if err != nil {
				return err // failure of configuration, not runtime
			}
		}
		grp.Go(func() error {
			return d.pollLocationLatestSamples(ctx, location, ll, checks)
		})
	}
	go func() {
		err := grp.Wait()
		if err != nil {
			d.logger.Error("driver stopped unexpectedly", zap.Error(err))
		}
	}()
	return nil
}

// deviceCheck returns the setup health check of the named device, creating it the first time.
// It returns nil if the check can't be created.
func (d *Driver) deviceCheck(name string) *healthpb.FaultCheck {
	if fc, ok := d.deviceChecks[name]; ok {
		return fc
	}
	fc, err := d.Health.NewFaultCheck(name, &healthpb.HealthCheck{
		Id:          "setup",
		DisplayName: "Device Setup",
		Description: "Device configured successfully",
	})
	if err != nil {
		if !errors.Is(err, healthpb.ErrAlreadyExists) {
			d.logger.Error("failed to create health check", zap.String("device", name), zap.Error(err))
		}
		return nil
	}
	if d.deviceChecks == nil {
		d.deviceChecks = make(map[string]*healthpb.FaultCheck)
	}
	d.deviceChecks[name] = fc
	return fc
}
