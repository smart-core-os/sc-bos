package bms

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/smart-core-os/sc-bos/pkg/auto/bms/config"
	"github.com/smart-core-os/sc-bos/pkg/proto/airtemperaturepb"
	"github.com/smart-core-os/sc-bos/pkg/proto/modepb"
	"github.com/smart-core-os/sc-bos/pkg/proto/typespb"
)

// failThenSucceedActions fails every write until ok is set, recording each write that reaches it.
type failThenSucceedActions struct {
	ok        bool
	airWrites int
	modeWrite int
}

var errNotFound = errors.New("not found")

func (a *failThenSucceedActions) UpdateAirTemperature(_ context.Context, req *airtemperaturepb.UpdateAirTemperatureRequest, ws *WriteState) error {
	a.airWrites++
	v := ws.AirTemperatures[req.Name]
	if !a.ok {
		v.set(ws.Now(), nil, errNotFound)
		ws.AirTemperatures[req.Name] = v
		return errNotFound
	}
	v.set(ws.Now(), req.State, nil)
	ws.AirTemperatures[req.Name] = v
	return nil
}

func (a *failThenSucceedActions) UpdateModeValues(_ context.Context, req *modepb.UpdateModeValuesRequest, ws *WriteState) error {
	a.modeWrite++
	v := ws.Modes[req.Name]
	if !a.ok {
		v.set(ws.Now(), nil, errNotFound)
		ws.Modes[req.Name] = v
		return errNotFound
	}
	v.set(ws.Now(), req.ModeValues, nil)
	ws.Modes[req.Name] = v
	return nil
}

// TestCacheWriteAction_failedWriteRetried reproduces the start-up sequence: a write fails, then the device reports
// the value we want. The next attempt must write again rather than return the cached error.
func TestCacheWriteAction_failedWriteRetried(t *testing.T) {
	now := time.Date(2026, 12, 2, 13, 30, 0, 0, time.UTC)
	ws := NewWriteState()
	ws.Now = func() time.Time { return now }
	inner := &failThenSucceedActions{}
	actions := CacheWriteAction(inner, 15*time.Minute)
	ctx := context.Background()

	airReq := &airtemperaturepb.UpdateAirTemperatureRequest{Name: "zone", State: &airtemperaturepb.AirTemperature{
		TemperatureGoal: &airtemperaturepb.AirTemperature_TemperatureSetPoint{TemperatureSetPoint: &typespb.Temperature{ValueCelsius: 21}},
	}}
	modeReq := &modepb.UpdateModeValuesRequest{Name: "zone", ModeValues: &modepb.ModeValues{Values: map[string]string{"hvac.mode": "auto"}}}

	// 1. the device isn't set up yet, so both writes fail
	if err := actions.UpdateAirTemperature(ctx, airReq, ws); !errors.Is(err, errNotFound) {
		t.Fatalf("first air write: got %v, want errNotFound", err)
	}
	if err := actions.UpdateModeValues(ctx, modeReq, ws); !errors.Is(err, errNotFound) {
		t.Fatalf("first mode write: got %v, want errNotFound", err)
	}

	// 2. the device comes up and reports the values we want; they're copied into the write state
	now = now.Add(time.Minute)
	rs := NewReadState()
	rs.Config = config.Root{}
	rs.AirTemperature["zone"] = Value[*airtemperaturepb.AirTemperature]{V: airReq.State, At: now}
	rs.Modes["zone"] = map[string]Value[string]{"hvac.mode": {V: "auto", At: now}}
	ws.CopyFromReadState(rs)
	inner.ok = true

	// 3. the retry must reach the device and succeed, not return the cached error
	if err := actions.UpdateAirTemperature(ctx, airReq, ws); err != nil {
		t.Fatalf("retried air write: got %v, want nil", err)
	}
	if err := actions.UpdateModeValues(ctx, modeReq, ws); err != nil {
		t.Fatalf("retried mode write: got %v, want nil", err)
	}
	if inner.airWrites != 2 || inner.modeWrite != 2 {
		t.Fatalf("writes reaching the device: air %d, mode %d; want 2 each", inner.airWrites, inner.modeWrite)
	}

	// 4. a successful write is still cached
	if err := actions.UpdateAirTemperature(ctx, airReq, ws); err != nil {
		t.Fatalf("cached air write: %v", err)
	}
	if inner.airWrites != 2 {
		t.Fatalf("successful write wasn't cached: %d air writes", inner.airWrites)
	}
}
