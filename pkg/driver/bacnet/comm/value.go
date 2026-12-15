package comm

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"

	"go.uber.org/multierr"

	"github.com/smart-core-os/gobacnet/property"
	bactypes "github.com/smart-core-os/gobacnet/types"
	"github.com/smart-core-os/gobacnet/types/objecttype"
	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/config"
	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/ctxerr"
	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/known"
)

func ReadProperty(ctx context.Context, client *Client, known known.Context, value config.ValueSource) (any, error) {
	device, object, property, err := value.Lookup(known)
	if err != nil {
		return nil, err
	}

	req := bactypes.ReadPropertyData{
		Object: bactypes.Object{
			ID: object.ID,
			Properties: []bactypes.Property{
				{ID: property, ArrayIndex: bactypes.ArrayAll},
			},
		},
	}
	res, err := client.ReadProperty(ctx, device, req)
	if err != nil {
		return nil, ctxerr.Cause(ctx, err)
	}
	if len(res.Object.Properties) == 0 {
		// Shouldn't happen, but has on occasion. I guess it depends how the device responds to our request
		return nil, errors.New("zero length object properties")
	}
	return value.Scaled(res.Object.Properties[0].Data), nil
}

type key struct {
	did bactypes.ObjectInstance
	oid bactypes.ObjectID
	pid property.ID
}

// ReadPropertiesChunked is like readProperties but splits values into chunks of at most chunkSize that are executed in parallel.
func ReadPropertiesChunked(ctx context.Context, client *Client, known known.Context, chunkSize int, values ...config.ValueSource) []any {
	if chunkSize == 0 {
		return ReadProperties(ctx, client, known, values...)
	}

	var wg sync.WaitGroup
	chunkCount := int(math.Ceil(float64(len(values)) / float64(chunkSize)))
	wg.Add(chunkCount)
	n := int(math.Ceil(float64(len(values)) / float64(chunkCount)))

	results := make([]any, len(values))

	for i := range chunkCount {
		from, to := i*n, (i+1)*n
		if to > len(values) {
			to = len(values)
		}
		go func() {
			defer wg.Done()
			props := ReadProperties(ctx, client, known, values[from:to]...)
			copy(results[from:to], props)
		}()
	}

	wg.Wait()
	return results
}

func ReadProperties(ctx context.Context, client *Client, known known.Context, values ...config.ValueSource) []any {
	res := make([]any, len(values))
	for i := range res {
		res[i] = ErrPropNotFound
	}

	resIndexes := make(map[key][]int)

	devices := make(map[bactypes.ObjectInstance]bactypes.Device)
	reqsPerDevice := make(map[bactypes.ObjectInstance]*bactypes.ReadMultipleProperty)

	for i, value := range values {
		device, object, prop, err := value.Lookup(known)
		if err != nil {
			res[i] = err
			continue
		}

		req, ok := reqsPerDevice[device.ID.Instance]
		if !ok {
			req = &bactypes.ReadMultipleProperty{}
			reqsPerDevice[device.ID.Instance] = req
			devices[device.ID.Instance] = device
		}

		// it's really unlikely that you're asking for multiple properties of the same object, but if you are,
		// the following should work anyway

		k := key{device.ID.Instance, object.ID, prop}
		resIndexes[k] = append(resIndexes[k], i)
		req.Objects = append(req.Objects, bactypes.Object{
			ID: object.ID,
			Properties: []bactypes.Property{
				{ID: prop, ArrayIndex: bactypes.ArrayAll},
			},
		})
	}

	for id, req := range reqsPerDevice {
		readMultiProperties(ctx, client, devices[id], *req, resIndexes, res)
	}

	for i, v := range res {
		res[i] = values[i].Scaled(v)
	}

	return res
}

func readMultiProperties(ctx context.Context, client *Client, device bactypes.Device, req bactypes.ReadMultipleProperty, resIndexes map[key][]int, res []any) {
	multiRes, err := client.ReadMultiProperty(ctx, device, req)
	if err != nil {
		// todo: be more conservative about which errors we try individual property reads for
		err = ctxerr.Cause(ctx, err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || IsRequestTimeout(err) {
			// stop early as ctx is done anyway, or the device isn't answering and reading each property would wait as long again
			for _, object := range req.Objects {
				for _, prop := range object.Properties {
					k := key{device.ID.Instance, object.ID, prop.ID}
					for _, i := range resIndexes[k] {
						res[i] = err
					}
				}
			}
			return
		}

		// check if there are errors recorded for individual properties
		var propErrLen int
		errs := multierr.Errors(err)
		for _, err := range errs {
			var propErr bactypes.PropertyAccessError
			if errors.As(err, &propErr) {
				propErrLen++
				k := key{device.ID.Instance, propErr.ObjectID, propErr.Property}
				for _, i := range resIndexes[k] {
					res[i] = err
				}
			}
		}
		if propErrLen != len(errs) {
			// read the properties one at a time as the multi read failed
			for _, object := range req.Objects {
				for _, prop := range object.Properties {
					oneRes, err := client.ReadProperty(ctx, device, bactypes.ReadPropertyData{
						Object: bactypes.Object{
							ID:         object.ID,
							Properties: []bactypes.Property{prop},
						},
					})
					if err != nil {
						k := key{device.ID.Instance, object.ID, prop.ID}
						for _, i := range resIndexes[k] {
							res[i] = ctxerr.Cause(ctx, err)
						}
						continue
					}
					multiRes.Objects = append(multiRes.Objects, oneRes.Object)
				}
			}
		}
	}

	for _, object := range multiRes.Objects {
		for _, prop := range object.Properties {
			k := key{device.ID.Instance, object.ID, prop.ID}
			for _, i := range resIndexes[k] {
				res[i] = prop.Data
			}
		}
	}
}

func AnyValue(data any) (any, error) {
	if err, ok := data.(error); ok {
		return nil, err
	}
	return data, nil
}

func Float64Value(data any) (float64, error) {
	switch v := data.(type) {
	case error:
		return 0, v
	case float32:
		return float64(v), nil
	case float64:
		return v, nil
	case uint32:
		return float64(v), nil
	case int32:
		return float64(v), nil
	}

	return 0, fmt.Errorf("unsupported conversion %T -> float64 for val %v", data, data)
}

func Float32Value(data any) (float32, error) {
	switch v := data.(type) {
	case error:
		return 0, v
	case float32:
		return v, nil
	case float64:
		return float32(v), nil
	case uint32:
		return float32(v), nil
	case int32:
		return float32(v), nil
	}

	return 0, fmt.Errorf("unsupported conversion %T -> float32 for val %v", data, data)
}

// ErrRejected marks a reading that was read but is not plausible, so it is dropped as if the read had failed.
var ErrRejected = errors.New("reading rejected")

// RejectedError is a reading dropped as implausible. It matches ErrRejected.
type RejectedError struct {
	Value  float64
	Reason string
}

func (e RejectedError) Error() string {
	return fmt.Sprintf("reading %v rejected: %s", e.Value, e.Reason)
}

func (e RejectedError) Is(target error) bool { return target == ErrRejected }

// CheckedFloat32Value is Float32Value for a reading from src, rejecting with ErrRejected any value that is not a
// finite float32 or is outside src's Min and Max.
// data is expected to be scaled already, as ReadProperties returns it.
func CheckedFloat32Value(src config.ValueSource, data any) (float32, error) {
	v, err := Float32Value(data)
	if err != nil {
		return 0, err
	}
	// checked after conversion so a float64 too big for a float32 is caught as infinite
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0, RejectedError{Value: float64(v), Reason: "not a finite number"}
	}
	if src.Min != nil && float64(v) < *src.Min {
		return 0, RejectedError{Value: float64(v), Reason: fmt.Sprintf("below min %v", *src.Min)}
	}
	if src.Max != nil && float64(v) > *src.Max {
		return 0, RejectedError{Value: float64(v), Reason: fmt.Sprintf("above max %v", *src.Max)}
	}
	return v, nil
}

func BoolValue(data any) (bool, error) {
	switch v := data.(type) {
	case error:
		return false, v
	case bool:
		return v, nil
	case int, int8, int16, int32, uint, uint8, uint16, uint32:
		return v == 1, nil
	}

	return false, fmt.Errorf("unsupported conversion %T -> bool for val %v", data, data)
}

func IntValue(data any) (int64, error) {
	switch v := data.(type) {
	case error:
		return 0, v
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case uint8:
		return int64(v), nil
	case uint16:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case int8:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case float32:
		return int64(v), nil
	case float64:
		return int64(v), nil
	}

	return 0, fmt.Errorf("unsupported conversion %T -> int for val %v", data, data)
}

func EnumValue(data any) (bactypes.Enumerated, error) {
	switch v := data.(type) {
	case error:
		return 0, v
	case uint8:
		return bactypes.Enumerated(v), nil
	case uint16:
		return bactypes.Enumerated(v), nil
	case uint32:
		return bactypes.Enumerated(v), nil
	case int8:
		return bactypes.Enumerated(v), nil
	case int16:
		return bactypes.Enumerated(v), nil
	case int32:
		return bactypes.Enumerated(v), nil
	}

	return 0, fmt.Errorf("unsupported conversion %T -> bactypes.Enumerated for val %v", data, data)
}

func StringValue(data any) (string, error) {
	switch v := data.(type) {
	case error:
		return "", v
	case string:
		return v, nil
	default:
		return fmt.Sprintf("%v", v), nil
	}
}

func BitStringValue(data any) (bactypes.BitString, error) {
	switch v := data.(type) {
	case error:
		return bactypes.BitString{}, v
	case bactypes.BitString:
		return v, nil
	}

	return bactypes.BitString{}, fmt.Errorf("unsupported conversion %T -> bactypes.BitString for val %v", data, data)
}

func WriteProperty(ctx context.Context, client *Client, known known.Context, value config.ValueSource, data any, priority uint) error {
	device, object, property, err := value.Lookup(known)
	if err != nil {
		return err
	}

	// data is in the trait's units, the device expects its own.
	data = value.Unscaled(data)
	data = massageValueForWrite(device, object, property, data)

	req := bactypes.ReadPropertyData{
		Object: bactypes.Object{
			ID: object.ID,
			Properties: []bactypes.Property{
				{
					ID:         property,
					ArrayIndex: bactypes.ArrayAll,
					Data:       data,
				},
			},
		},
	}
	writePriority := known.GetDeviceDefaultWritePriority(device.ID.Instance)

	if priority > 0 {
		writePriority = priority // allow overriding the device default priority with one given if non-zero
	}
	err = client.WriteProperty(ctx, device, req, writePriority)
	return ctxerr.Cause(ctx, err)
}

// massageValueForWrite converts value to a more correct type for the given BACnet object and property.
// For example BinaryValue.PresentValue is defined to be of type enumeration, which looks very much like a uint32, but not exactly so we convert it here.
func massageValueForWrite(_ bactypes.Device, obj bactypes.Object, prop property.ID, value any) any {
	switch obj.ID.Type {
	case objecttype.BinaryValue, objecttype.BinaryOutput:
		switch prop {
		case property.PresentValue:
			switch v := value.(type) {
			case bool:
				if v {
					return bactypes.Enumerated(1)
				} else {
					return bactypes.Enumerated(0)
				}
			case float32:
				return bactypes.Enumerated(v)
			case float64:
				return bactypes.Enumerated(v)
			case int:
				return bactypes.Enumerated(v)
			case int8:
				return bactypes.Enumerated(v)
			case int16:
				return bactypes.Enumerated(v)
			case int32:
				return bactypes.Enumerated(v)
			case int64:
				return bactypes.Enumerated(v)
			case uint:
				return bactypes.Enumerated(v)
			case uint32:
				return bactypes.Enumerated(v)
			case uint64:
				return bactypes.Enumerated(v)
			}
		}
	case objecttype.MultiStateOutput:
		switch prop {
		case property.PresentValue:
			switch v := value.(type) {
			case float32:
				return uint32(v)
			case float64:
				return uint32(v)
			case int:
				return uint32(v)
			case int8:
				return uint32(v)
			case int16:
				return uint32(v)
			case int32:
				return uint32(v)
			case int64:
				return uint32(v)
			}
		}
	}
	return value
}

// EngineeringUnits is the BACnet engineering units type (uint16).
type EngineeringUnits uint16

// unitSymbols maps BACnet EngineeringUnits → shorthand symbol.
var unitSymbols = map[EngineeringUnits]string{
	0:  "m²",
	1:  "ft²",
	2:  "mA",
	3:  "A",
	4:  "Ω",
	5:  "V",
	6:  "kV",
	7:  "MV",
	8:  "V·A",
	9:  "kV·A",
	10: "MV·A",
	14: "° phase",
	15: "power factor",
	16: "J",
	17: "kJ",
	18: "W·h",
	19: "kW·h",
	20: "Btu",
	21: "thm (US)",
	22: "ton/h",
	23: "J/kg·dry air",
	24: "Btu/lb·dry air",
	25: "cph", // cycles per hour
	26: "cpm", // cycles per minute
	27: "Hz",
	28: "g/kg·dry air",
	29: "%RH",
	30: "mm",
	31: "m",
	32: "in",
	33: "ft",
	34: "W/ft²",
	35: "W/m²",
	36: "lm",
	37: "lx",
	38: "fc",
	39: "kg",
	40: "lb",
	41: "ton",
	42: "kg/s",
	43: "kg/min",
	44: "kg/h",
	45: "lb/min",
	46: "lb/h",
	47: "W",
	48: "kW",
	49: "MW",
	50: "Btu/h",
	51: "hp",
	52: "TR", // ton of refrigeration
	53: "Pa",
	54: "kPa",
	55: "bar",
	56: "psi",
	57: "cmH₂O",
	58: "inH₂O",
	59: "mmHg",
	60: "cmHg",
	61: "inHg",
	62: "°C",
	63: "K",
	64: "°F",
	65: "°C·d", // degree days Celsius
	66: "°F·d", // degree days Fahrenheit
	67: "yr",
	68: "mo",
	69: "wk",
	70: "d",
	71: "h",
	72: "min",
	73: "s",
	74: "m/s",
	75: "km/h",
	76: "ft/s",
	77: "ft/min",
	78: "mph",
	79: "ft³",
	80: "m³",
	81: "gal (Imp)",
	82: "L",
	83: "gal (US)",
	84: "cfm",
	85: "m³/s",
	86: "gal (Imp)/min",
	87: "L/s",
	88: "L/min",
	89: "gpm (US)",
	90: "°",
	91: "°C/h",
	92: "°C/min",
	93: "°F/h",
	94: "°F/min",
	95: "unitless",
	96: "ppm",
	97: "ppb",
	98: "%",
}

// String implements fmt.Stringer.
func (u EngineeringUnits) String() string {
	if s, ok := u.Symbol(); ok {
		return s
	}
	return "Unknown(" + strconv.Itoa(int(u)) + ")"
}

// Symbol returns the shorthand symbol for u, and false if u isn't one we know.
func (u EngineeringUnits) Symbol() (string, bool) {
	s, ok := unitSymbols[u]
	return s, ok
}
