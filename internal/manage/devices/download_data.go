package devices

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/smart-core-os/sc-bos/pkg/proto/accesspb"
	"github.com/smart-core-os/sc-bos/pkg/proto/airqualitysensorpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/airtemperaturepb"
	"github.com/smart-core-os/sc-bos/pkg/proto/allocationpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/enterleavesensorpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/fanspeedpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/lightpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/meterpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/occupancysensorpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/openclosepb"
	"github.com/smart-core-os/sc-bos/pkg/proto/soundsensorpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/timepb"
	"github.com/smart-core-os/sc-bos/pkg/proto/transportpb"
	"github.com/smart-core-os/sc-bos/pkg/trait"
)

// getTraitInfo returns the data we support exporting via the DevicesApi download endpoint.
func (s *Server) getTraitInfo() map[string]traitInfo {
	// Note: I want this to be dynamic, however, there are a few issues preventing this:
	// 1. The protoregistry.Files and Types does not include gateway discovered types so we can't use that
	// 2. Not all data for traits is useful, so we need to filter out the useful data
	// 3. Property names aren't that useful to users so some transformation is needed
	// 4. Not all traits include the relevant info in their Api aspect. Check the meter one for where the unit comes from.

	return map[string]traitInfo{
		string(accesspb.TraitName): {
			headers: []string{"access.grant", "access.reason", "access.actor.name", "access.actor.title", "access.actor.displayname", "access.actor.email"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := accesspb.NewAccessApiClient(s.m.ClientConn())
				data, err := c.GetLastAccessAttempt(ctx, &accesspb.GetLastAccessAttemptRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return accessAttemptToRow(data), nil
			},
		},
		string(allocationpb.TraitName): {
			headers: []string{"allocation.state", "allocation.actor.title", "allocation.groupId", "allocation.allocationTotal", "allocation.unallocationTotal"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := allocationpb.NewAllocationApiClient(s.m.ClientConn())
				data, err := c.GetAllocation(ctx, &allocationpb.GetAllocationRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return allocationToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := allocationpb.NewAllocationHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListAllocationHistory(ctx, &allocationpb.ListAllocationHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.AllocationRecords))
						for _, record := range page.AllocationRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: allocationToRow(record.GetAllocation()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(meterpb.TraitName): {
			headers: []string{"meter.usage", "meter.unit", "meter.produced", "meter.producedunit"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := meterpb.NewMeterApiClient(s.m.ClientConn())
				data, err := c.GetMeterReading(ctx, &meterpb.GetMeterReadingRequest{Name: name})
				if err != nil {
					return nil, err
				}

				var unit, producedUnit string
				ci := meterpb.NewMeterInfoClient(s.m.ClientConn())
				if info, err := ci.DescribeMeterReading(ctx, &meterpb.DescribeMeterReadingRequest{Name: name}); err == nil {
					unit, producedUnit = info.GetUsageUnit(), info.GetProducedUnit()
				}
				return meterReadingToRow(data, unit, producedUnit), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := meterpb.NewMeterHistoryClient(s.m.ClientConn())
				ci := meterpb.NewMeterInfoClient(s.m.ClientConn())
				var unit, producedUnit string
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						if token == "" {
							// fetch info the first time
							if info, err := ci.DescribeMeterReading(ctx, &meterpb.DescribeMeterReadingRequest{Name: name}); err == nil {
								unit, producedUnit = info.GetUsageUnit(), info.GetProducedUnit()
							}
						}

						page, err := c.ListMeterReadingHistory(ctx, &meterpb.ListMeterReadingHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.MeterReadingRecords))
						for _, record := range page.MeterReadingRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: meterReadingToRow(record.GetMeterReading(), unit, producedUnit),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.AirQualitySensor): {
			headers: []string{"iaq.co2", "iaq.voc", "iaq.vocdensity", "iaq.pressure", "iaq.comfort", "iaq.infectionrisk", "iaq.score", "iaq.pm1", "iaq.pm25", "iaq.pm10", "iaq.airchange"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := airqualitysensorpb.NewAirQualitySensorApiClient(s.m.ClientConn())
				data, err := c.GetAirQuality(ctx, &airqualitysensorpb.GetAirQualityRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return airQualityToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := airqualitysensorpb.NewAirQualitySensorHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListAirQualityHistory(ctx, &airqualitysensorpb.ListAirQualityHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.AirQualityRecords))
						for _, record := range page.AirQualityRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: airQualityToRow(record.GetAirQuality()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.AirTemperature): {
			headers: []string{"airtemperature.temperature", "airtemperature.humidity", "airtemperature.setpoint", "airtemperature.mode"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := airtemperaturepb.NewAirTemperatureApiClient(s.m.ClientConn())
				data, err := c.GetAirTemperature(ctx, &airtemperaturepb.GetAirTemperatureRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return airTemperatureToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := airtemperaturepb.NewAirTemperatureHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListAirTemperatureHistory(ctx, &airtemperaturepb.ListAirTemperatureHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.AirTemperatureRecords))
						for _, record := range page.AirTemperatureRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: airTemperatureToRow(record.GetAirTemperature()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.Electric): {
			headers: electricHeaders(),
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := electricpb.NewElectricApiClient(s.m.ClientConn())
				data, err := c.GetDemand(ctx, &electricpb.GetDemandRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return electricDemandToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := electricpb.NewElectricHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListElectricDemandHistory(ctx, &electricpb.ListElectricDemandHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.ElectricDemandRecords))
						for _, record := range page.ElectricDemandRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: electricDemandToRow(record.GetElectricDemand()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.EnterLeaveSensor): {
			headers: []string{"enterleave.entertotal", "enterleave.leavetotal"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := enterleavesensorpb.NewEnterLeaveSensorApiClient(s.m.ClientConn())
				data, err := c.GetEnterLeaveEvent(ctx, &enterleavesensorpb.GetEnterLeaveEventRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return enterLeaveEventToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := enterleavesensorpb.NewEnterLeaveSensorHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListEnterLeaveSensorHistory(ctx, &enterleavesensorpb.ListEnterLeaveHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.EnterLeaveRecords))
						for _, record := range page.EnterLeaveRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: enterLeaveEventToRow(record.GetEnterLeaveEvent()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.FanSpeed): {
			headers: []string{"fanspeed.percentage", "fanspeed.preset"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := fanspeedpb.NewFanSpeedApiClient(s.m.ClientConn())
				data, err := c.GetFanSpeed(ctx, &fanspeedpb.GetFanSpeedRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return fanSpeedToRow(data), nil
			},
		},
		string(trait.Light): {
			headers: []string{"light.level", "light.preset"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := lightpb.NewLightApiClient(s.m.ClientConn())
				data, err := c.GetBrightness(ctx, &lightpb.GetBrightnessRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return brightnessToRow(data), nil
			},
		},
		string(trait.OccupancySensor): {
			headers: []string{"occupancy.state", "occupancy.peoplecount", "occupancy.changetime"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := occupancysensorpb.NewOccupancySensorApiClient(s.m.ClientConn())
				data, err := c.GetOccupancy(ctx, &occupancysensorpb.GetOccupancyRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return occupancyToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := occupancysensorpb.NewOccupancySensorHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListOccupancyHistory(ctx, &occupancysensorpb.ListOccupancyHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.OccupancyRecords))
						for _, record := range page.OccupancyRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: occupancyToRow(record.GetOccupancy()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(trait.OpenClose): {
			headers: []string{"openclose.openpercent"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := openclosepb.NewOpenCloseApiClient(s.m.ClientConn())
				data, err := c.GetPositions(ctx, &openclosepb.GetOpenClosePositionsRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return openClosePositionsToRow(data), nil
			},
		},
		string(soundsensorpb.TraitName): {
			headers: []string{"sound.pressurelevel"},
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := soundsensorpb.NewSoundSensorApiClient(s.m.ClientConn())
				data, err := c.GetSoundLevel(ctx, &soundsensorpb.GetSoundLevelRequest{Name: name})
				if err != nil {
					return nil, err
				}
				return soundLevelToRow(data), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := soundsensorpb.NewSoundSensorHistoryClient(s.m.ClientConn())
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						page, err := c.ListSoundLevelHistory(ctx, &soundsensorpb.ListSoundLevelHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.SoundLevelRecords))
						for _, record := range page.SoundLevelRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: soundLevelToRow(record.GetSoundLevel()),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
		string(transportpb.TraitName): {
			headers: transportHeaders,
			get: func(ctx context.Context, name string) (map[string]string, error) {
				c := transportpb.NewTransportApiClient(s.m.ClientConn())
				data, err := c.GetTransport(ctx, &transportpb.GetTransportRequest{Name: name})
				if err != nil {
					return nil, err
				}
				ci := transportpb.NewTransportInfoClient(s.m.ClientConn())
				support, _ := ci.DescribeTransport(ctx, &transportpb.DescribeTransportRequest{Name: name})
				return transportToRow(data, support), nil
			},
			history: func(name string, period *timepb.Period, pageSize int32) *historyCursor {
				c := transportpb.NewTransportHistoryClient(s.m.ClientConn())
				ci := transportpb.NewTransportInfoClient(s.m.ClientConn())
				var support *transportpb.TransportSupport
				return &historyCursor{
					getPage: func(ctx context.Context, token string) ([]historyRecord, string, error) {
						if token == "" {
							// fetch info the first time
							support, _ = ci.DescribeTransport(ctx, &transportpb.DescribeTransportRequest{Name: name})
						}

						page, err := c.ListTransportHistory(ctx, &transportpb.ListTransportHistoryRequest{
							Name:      name,
							PageToken: token,
							PageSize:  pageSize,
							Period:    period,
						})
						if err != nil {
							return nil, "", err
						}

						records := make([]historyRecord, 0, len(page.TransportRecords))
						for _, record := range page.TransportRecords {
							records = append(records, historyRecord{
								at:   record.GetRecordTime().AsTime(),
								vals: transportToRow(record.GetTransport(), support),
							})
						}
						return records, page.NextPageToken, nil
					},
				}
			},
		},
	}
}

type historyCursor struct {
	getPage func(ctx context.Context, token string) ([]historyRecord, string, error)
	gotPage bool            // have we called getPage yet?
	page    []historyRecord // page[0] is the next record to return
	err     error
	token   string
}

// Head returns the next record in the history, or io.EOF if there are no more records.
// Head may request the data from the server if more data is available.
// Call use() on the returned record to advance the cursor.
func (c *historyCursor) Head(ctx context.Context) (historyRecord, error) {
	// get if we've never got before, or we need another page (and there is one)
	if !c.gotPage || len(c.page) == 0 && c.token != "" {
		c.gotPage = true
		c.page, c.token, c.err = c.getPage(ctx, c.token)
	}
	if c.err != nil {
		return historyRecord{}, c.err
	}
	if len(c.page) == 0 {
		return historyRecord{}, io.EOF
	}
	record := c.page[0]
	record.use = func() {
		c.page = c.page[1:]
	}
	return record, nil
}

type historyRecord struct {
	at   time.Time
	vals map[string]string
	use  func()
}

func allocationToRow(d *allocationpb.Allocation) map[string]string {
	vals := make(map[string]string)
	vals["allocation.state"] = d.GetState().String()
	if actor := d.GetActor(); actor != nil {
		vals["allocation.actor.title"] = actor.Title
	}
	vals["allocation.groupId"] = d.GetGroupId()
	vals["allocation.allocationTotal"] = fmt.Sprintf("%d", d.GetAllocationTotal())
	vals["allocation.unallocationTotal"] = fmt.Sprintf("%d", d.GetUnallocationTotal())
	return vals
}

func accessAttemptToRow(d *accesspb.AccessAttempt) map[string]string {
	vals := make(map[string]string)
	vals["access.grant"] = d.GetGrant().String()
	vals["access.reason"] = d.GetReason()
	if actor := d.GetActor(); actor != nil {
		vals["access.actor.name"] = actor.Name
		vals["access.actor.title"] = actor.Title
		vals["access.actor.displayname"] = actor.DisplayName
		vals["access.actor.email"] = actor.Email
	}
	return vals
}

func meterReadingToRow(d *meterpb.MeterReading, unit, producedUnit string) map[string]string {
	vals := map[string]string{
		"meter.usage": fmt.Sprintf("%.3f", d.Usage),
		"meter.unit":  unit,
		// Only meters that actually produce get a value, consumption-only meters report 0.
		// Both keys are always present: history rows are written from a map reused between records,
		// so omitting a key would leave the previous record's produced value in place.
		"meter.produced":     "",
		"meter.producedunit": "",
	}
	if produced := d.GetProduced(); produced > 0 {
		if producedUnit == "" {
			producedUnit = unit // devices that produce usually declare the one unit and measure both in it
		}
		vals["meter.produced"] = fmt.Sprintf("%.3f", produced)
		vals["meter.producedunit"] = producedUnit
	}
	return vals
}

func airQualityToRow(d *airqualitysensorpb.AirQuality) map[string]string {
	vals := make(map[string]string)
	if d.CarbonDioxideLevel != nil {
		vals["iaq.co2"] = fmt.Sprintf("%.3f", *d.CarbonDioxideLevel)
	}
	if d.VolatileOrganicCompounds != nil {
		vals["iaq.voc"] = fmt.Sprintf("%.3f", *d.VolatileOrganicCompounds)
	}
	if d.VolatileOrganicCompoundsDensity != nil {
		vals["iaq.vocdensity"] = fmt.Sprintf("%.3f", *d.VolatileOrganicCompoundsDensity)
	}
	if d.AirPressure != nil {
		vals["iaq.pressure"] = fmt.Sprintf("%.3f", *d.AirPressure)
	}
	if d.Comfort != airqualitysensorpb.AirQuality_COMFORT_UNSPECIFIED {
		vals["iaq.comfort"] = d.Comfort.String()
	}
	if d.InfectionRisk != nil {
		vals["iaq.infectionrisk"] = fmt.Sprintf("%.3f", *d.InfectionRisk)
	}
	if d.Score != nil {
		vals["iaq.score"] = fmt.Sprintf("%.3f", *d.Score)
	}
	if d.ParticulateMatter_1 != nil {
		vals["iaq.pm1"] = fmt.Sprintf("%.3f", *d.ParticulateMatter_1)
	}
	if d.ParticulateMatter_25 != nil {
		vals["iaq.pm25"] = fmt.Sprintf("%.3f", *d.ParticulateMatter_25)
	}
	if d.ParticulateMatter_10 != nil {
		vals["iaq.pm10"] = fmt.Sprintf("%.3f", *d.ParticulateMatter_10)
	}
	if d.AirChangePerHour != nil {
		vals["iaq.airchange"] = fmt.Sprintf("%.3f", *d.AirChangePerHour)
	}
	return vals
}

func airTemperatureToRow(d *airtemperaturepb.AirTemperature) map[string]string {
	vals := make(map[string]string)
	if d.AmbientTemperature != nil {
		vals["airtemperature.temperature"] = fmt.Sprintf("%.1f", d.AmbientTemperature.ValueCelsius)
	}
	if d.AmbientHumidity != nil {
		vals["airtemperature.humidity"] = fmt.Sprintf("%.1f", *d.AmbientHumidity)
	}
	if d.GetTemperatureSetPoint() != nil {
		vals["airtemperature.setpoint"] = fmt.Sprintf("%.1f", d.GetTemperatureSetPoint().ValueCelsius)
	}
	if d.Mode != airtemperaturepb.AirTemperature_MODE_UNSPECIFIED {
		vals["airtemperature.mode"] = d.Mode.String()
	}
	return vals
}

func electricDemandToRow(d *electricpb.ElectricDemand) map[string]string {
	// Every column is present, so a history record copied over the previous one's row clears what it doesn't report.
	headers := electricHeaders()
	vals := make(map[string]string, len(headers))
	for _, h := range headers {
		vals[h] = ""
	}
	if d.Current != 0 {
		vals["electric.current"] = fmt.Sprintf("%.3f", d.Current)
	}
	if d.Voltage != nil {
		vals["electric.voltage"] = fmt.Sprintf("%.3f", *d.Voltage)
	}
	if d.PowerFactor != nil {
		vals["electric.powerfactor"] = fmt.Sprintf("%.3f", *d.PowerFactor)
	}
	if d.RealPower != nil {
		vals["electric.realpower"] = fmt.Sprintf("%.3f", *d.RealPower)
	}
	if d.ApparentPower != nil {
		vals["electric.apparentpower"] = fmt.Sprintf("%.3f", *d.ApparentPower)
	}
	if d.ReactivePower != nil {
		vals["electric.reactivepower"] = fmt.Sprintf("%.3f", *d.ReactivePower)
	}
	for i, p := range d.Phases {
		if i >= len(electricLineVoltageCols) {
			break // only three-phase supplies have columns
		}
		for _, c := range electricPhaseCols {
			if v := c.get(p); v != nil {
				vals[fmt.Sprintf(c.col, i+1)] = fmt.Sprintf("%.3f", *v)
			}
		}
		if p.LineVoltage != nil {
			vals[electricLineVoltageCols[i]] = fmt.Sprintf("%.3f", *p.LineVoltage)
		}
	}
	if d.NeutralCurrent != nil {
		vals["electric.neutralcurrent"] = fmt.Sprintf("%.3f", *d.NeutralCurrent)
	}
	if d.Frequency != nil {
		vals["electric.frequency"] = fmt.Sprintf("%.3f", *d.Frequency)
	}
	return vals
}

// electricPhaseCols are the columns repeated for each phase, in header order. %d is the phase number, 1 for L1.
var electricPhaseCols = []struct {
	col string
	get func(*electricpb.ElectricPhase) *float32
}{
	{"electric.l%d.current", func(p *electricpb.ElectricPhase) *float32 { return p.Current }},
	{"electric.l%d.voltage", func(p *electricpb.ElectricPhase) *float32 { return p.Voltage }},
	{"electric.l%d.powerfactor", func(p *electricpb.ElectricPhase) *float32 { return p.PowerFactor }},
	{"electric.l%d.realpower", func(p *electricpb.ElectricPhase) *float32 { return p.RealPower }},
	{"electric.l%d.apparentpower", func(p *electricpb.ElectricPhase) *float32 { return p.ApparentPower }},
	{"electric.l%d.reactivepower", func(p *electricpb.ElectricPhase) *float32 { return p.ReactivePower }},
}

// electricLineVoltageCols holds the column for each phase's line voltage: phase 1's is L1-L2, and so on.
var electricLineVoltageCols = [...]string{"electric.l1l2.voltage", "electric.l2l3.voltage", "electric.l3l1.voltage"}

// electricHeaders lists the totals first, so the columns that existed before per-phase values keep their place.
func electricHeaders() []string {
	h := []string{"electric.current", "electric.voltage", "electric.powerfactor", "electric.realpower", "electric.apparentpower", "electric.reactivepower"}
	for n := 1; n <= len(electricLineVoltageCols); n++ {
		for _, c := range electricPhaseCols {
			h = append(h, fmt.Sprintf(c.col, n))
		}
	}
	h = append(h, electricLineVoltageCols[:]...)
	return append(h, "electric.neutralcurrent", "electric.frequency")
}

func enterLeaveEventToRow(d *enterleavesensorpb.EnterLeaveEvent) map[string]string {
	vals := make(map[string]string)
	vals["enterleave.entertotal"] = fmt.Sprintf("%d", d.GetEnterTotal())
	vals["enterleave.leavetotal"] = fmt.Sprintf("%d", d.GetLeaveTotal())
	return vals
}

func fanSpeedToRow(d *fanspeedpb.FanSpeed) map[string]string {
	vals := make(map[string]string)
	vals["fanspeed.percentage"] = fmt.Sprintf("%.1f", d.Percentage)
	vals["fanspeed.preset"] = d.Preset
	return vals
}

func brightnessToRow(d *lightpb.Brightness) map[string]string {
	vals := make(map[string]string)
	vals["light.level"] = fmt.Sprintf("%.1f", d.LevelPercent)
	if d.Preset != nil {
		vals["light.preset"] = d.Preset.Name
	}
	return vals
}

func occupancyToRow(d *occupancysensorpb.Occupancy) map[string]string {
	vals := make(map[string]string)
	vals["occupancy.state"] = d.State.String()
	vals["occupancy.peoplecount"] = fmt.Sprintf("%d", d.PeopleCount)
	if d.StateChangeTime != nil {
		vals["occupancy.changetime"] = d.StateChangeTime.AsTime().Format(time.RFC3339)
	}
	return vals
}

func openClosePositionsToRow(d *openclosepb.OpenClosePositions) map[string]string {
	vals := make(map[string]string)
	if len(d.States) != 1 {
		return vals
	}
	pos := d.States[0]
	vals["openclose.openpercent"] = fmt.Sprintf("%.1f", pos.OpenPercent)
	return vals
}

func soundLevelToRow(d *soundsensorpb.SoundLevel) map[string]string {
	vals := make(map[string]string)
	if d.SoundPressureLevel != nil {
		vals["sound.pressurelevel"] = fmt.Sprintf("%.1f", *d.SoundPressureLevel)
	}
	return vals
}

var transportHeaders = []string{"transport.floor", "transport.direction", "transport.doors", "transport.load", "transport.loadunit", "transport.speed", "transport.speedunit", "transport.operatingmode"}

// transportToRow writes a lift's or escalator's Transport as the trait has it: enum names, and the load and
// speed units from its TransportSupport (nil when the device isn't described), which the trait leaves to the
// driver. The doors' states go in one column in the trait's door order, separated by ";", since a transport
// has any number of doors. Only the values connecttelemetry streams are written: Smart Core Connect imports
// these columns onto the same fields, so a renamed column or a change in how one is written needs the same
// change in its import.
//
// Every column is written, blank when the value is unset. A history download reuses a device's row from one
// record to the next, so a column left unwritten would repeat the previous record's value, and an import would
// read a load or floor the transport never reported.
func transportToRow(d *transportpb.Transport, support *transportpb.TransportSupport) map[string]string {
	vals := make(map[string]string, len(transportHeaders))
	for _, h := range transportHeaders {
		vals[h] = ""
	}
	if d == nil {
		return vals
	}
	vals["transport.floor"] = d.GetActualPosition().GetFloor()
	vals["transport.direction"] = d.GetMovingDirection().String()
	if doors := d.GetDoors(); len(doors) > 0 {
		statuses := make([]string, len(doors))
		for i, door := range doors {
			statuses[i] = door.GetStatus().String()
		}
		vals["transport.doors"] = strings.Join(statuses, ";")
	}
	if d.Load != nil {
		vals["transport.load"] = fmt.Sprintf("%.3f", d.GetLoad())
		vals["transport.loadunit"] = support.GetLoadUnit()
	}
	if d.Speed != nil {
		vals["transport.speed"] = fmt.Sprintf("%.3f", d.GetSpeed())
		vals["transport.speedunit"] = support.GetSpeedUnit()
	}
	vals["transport.operatingmode"] = d.GetOperatingMode().String()
	return vals
}
