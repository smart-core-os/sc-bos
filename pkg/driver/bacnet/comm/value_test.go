package comm

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/config"
)

func valueSource(t *testing.T, raw string) config.ValueSource {
	t.Helper()
	var vs config.ValueSource
	if err := json.Unmarshal([]byte(raw), &vs); err != nil {
		t.Fatal(err)
	}
	return vs
}

func TestCheckedFloat32Value(t *testing.T) {
	plain := valueSource(t, `{"device":1,"object":"AnalogInput:1"}`)
	ranged := valueSource(t, `{"device":1,"object":"AnalogInput:1","min":0,"max":250}`)

	accepted := []struct {
		name string
		src  config.ValueSource
		in   any
		want float32
	}{
		{"float32", plain, float32(12.5), 12.5},
		{"float64", plain, float64(12.5), 12.5},
		{"uint32", plain, uint32(7), 7},
		{"negative without limits", plain, float32(-3), -3},
		{"at min", ranged, float32(0), 0},
		{"at max", ranged, float32(250), 250},
	}
	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CheckedFloat32Value(tt.src, tt.in)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	rejected := []struct {
		name string
		src  config.ValueSource
		in   any
	}{
		{"NaN", plain, float32(math.NaN())},
		{"+Inf", plain, float32(math.Inf(1))},
		{"-Inf", plain, math.Inf(-1)},
		{"float64 too big for float32", plain, 1e300},
		{"below min", ranged, float32(-0.5)},
		{"above max", ranged, float32(250.5)},
		{"NaN with limits", ranged, float32(math.NaN())},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			_, err := CheckedFloat32Value(tt.src, tt.in)
			if !errors.Is(err, ErrRejected) {
				t.Errorf("err = %v, want ErrRejected", err)
			}
		})
	}

	t.Run("a failed read is passed on, not rejected", func(t *testing.T) {
		readErr := errors.New("no response")
		_, err := CheckedFloat32Value(ranged, readErr)
		if !errors.Is(err, readErr) || errors.Is(err, ErrRejected) {
			t.Errorf("err = %v, want the read error", err)
		}
	})

	t.Run("only min", func(t *testing.T) {
		src := valueSource(t, `{"device":1,"object":"AnalogInput:1","min":10}`)
		if _, err := CheckedFloat32Value(src, float32(1e9)); err != nil {
			t.Errorf("large value: err = %v", err)
		}
		if _, err := CheckedFloat32Value(src, float32(9)); !errors.Is(err, ErrRejected) {
			t.Errorf("below min: err = %v, want ErrRejected", err)
		}
	})
}
