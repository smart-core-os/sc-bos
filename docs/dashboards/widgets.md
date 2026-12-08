# Dashboard Widgets

## Energy Widgets

### Energy Consumption Widget

![Energy Consumption Widget](../assets/dashboard/widgets/energy-consumption.png)

Shows the total energy consumed, as measured by meters, over a specified time period.
The time period is something like day, week, month.
Can also show other metered consumption, like water or gas.

### Energy History Widget

![Energy History Widget](../assets/dashboard/widgets/energy-history.png)

Shows the energy consumed over a time period divided into time buckets and stacked by source.
Can show consumption and generation, above and below the line respectively.

### Energy Power Compare Widget

![Energy Power Compare Widget](../assets/dashboard/widgets/energy-power-compare.png)

Compares the current power consumption of one or more sources, showing a total.

### Energy Demand History Widget

![Energy Demand History Widget](../assets/dashboard/widgets/energy-demand-history.png)

Shows comparative or stacked historical electrical demand for one or more sources over time.
Has similar controls to the [Energy History Widget](#energy-history-widget), but averages the kW usage over each time
period, rather than summing the kWh used.
Can be configured to show different power metrics such as apparent power (kVA), reactive power (kVAR), or current (A).

### Energy Power Widget

![Energy Power Widget](../assets/dashboard/widgets/energy-power-history.png)

An alternative to the [Energy History Widget](#energy-history-widget) that also shows a total summary.

### Meter Register History Widget

![Meter Register History Widget](../assets/dashboard/widgets/meter-register-history.png)

Lets the user pick one or more meters, one register (meter usage or produced, power, current, voltage or power
factor), a date range and an interval, and charts the recorded history.
Instantaneous registers show the average in each interval; usage and produced show how much the meter reading went up
in each interval, in the meter's own unit.
Export CSV downloads the charted values, one row per interval and one column per meter shown on the chart.

It reads the Meter and Electric trait history the controller records, so each meter needs a `history` automation for
the traits it should chart.
Instantaneous registers read every record in the range, 1,000 at a time, so long ranges of one-minute data are slow to
load; the widget warns while such a range loads and shows progress.
Usage and produced read only the last reading in each interval when that is quicker.
An interval with nothing recorded is left as a gap in the chart and an empty CSV cell.
History only records a reading when it changes, unless the automation's `source.maxInterval` is set, so an idle meter
leaves gaps too.
To chart every one-minute interval, read the meter on the minute (`source.pollingSchedule: "* * * * *"`) and set
`maxInterval` to `"1m"`: a changing value is then recorded once a minute, on the minute.
A value that isn't changing is recorded by the heartbeat, which reads the meter `maxInterval` after the last record,
so those records drift slightly later and leave the odd interval empty.
Don't set `maxInterval` shorter than the polling period: the heartbeat reads the meter whenever nothing has been
recorded for `maxInterval`, so `"55s"` records a changing value twice in most minutes, at about :55 and again at :00.
Without a polling schedule every change is recorded as it arrives, and `maxInterval` only fills in for an idle meter;
there, `"55s"` puts a record in every one-minute interval.
With that set, a gap means the meter couldn't be read.
CSV times include the UTC offset, so the repeated hour when the clocks go back stays distinct.
When the range includes now, the chart adds each interval as it ends without reloading the rest.

```json
{
  "component": "builtin:history/RegisterHistoryCard",
  "props": {
    "title": "Meter Readings",
    "register": "meter.usage",
    "names": ["van/uk/brum/ugs/devices/EMT-L00-01"],
    "start": "day-7",
    "end": "day",
    "interval": "auto"
  }
}
```

All props are optional and only set what the page opens with.
`register` is one of:

- Meter: `meter.usage` or `meter.produced`.
- Electric totals: `electric.realPower`, `electric.apparentPower`, `electric.reactivePower`, `electric.current`,
  `electric.voltage` or `electric.powerFactor`.
- Supply: `electric.neutralCurrent` or `electric.frequency`.
- Per phase, where `<n>` is 1, 2 or 3: `electric.l<n>.realPower`, `electric.l<n>.apparentPower`,
  `electric.l<n>.reactivePower`, `electric.l<n>.current`, `electric.l<n>.voltage` (line-to-neutral) or
  `electric.l<n>.powerFactor`, for example `electric.l1.current`.
- Line-to-line voltage: `electric.l1l2.voltage`, `electric.l2l3.voltage` or `electric.l3l1.voltage`.

A meter that doesn't report a register, such as L2 on a single-phase meter, charts as a gap.

`interval` is `auto`, `1m`, `5m`, `15m`, `1h`, `1d` or `1M`.

## Environmental Widgets

### Environmental Air Quality Widget

![Environmental Air Quality Widget](../assets/dashboard/widgets/environmental-air-quality.png)

Shows the current air quality for a single device.

### Environmental Air Quality History Widget

![Environmental Air Quality History Widget](../assets/dashboard/widgets/environmental-air-quality-history.png)

Shows historical readings for a single air quality metric for a single device over time.

### Environmental Card

![Environmental Card](../assets/dashboard/widgets/environmental-card.png)

Shows temperature and humidity readings for one or two devices.

## General Widgets

### General Data and Time Widget

![General Date and Time Widget](../assets/dashboard/widgets/general-date-and-time.png)

Shows the current date and time.

### General Smart Core Status Widget

![General Smart Core Status Widget](../assets/dashboard/widgets/general-sc-status.png)

Shows the status of the Smart Core cohort, just like on the app toolbar.

### General OpenWeather Map Widget

![General OpenWeather Map Widget](../assets/dashboard/widgets/general-open-weather-map.png)

Shows the current weather for a location using the OpenWeather API.
Needs an API key to work.

## Graphic Widgets

The graphic widget is described by [a dedicated page](../feats/opsui-graphics.md).
This widget can show any SVG graphic and bind it to data sources and make it interactive.

<p>
<img src="../assets/dashboard/widgets/graphic-fcu.png" alt="FCU Graphic Widget" height="150">
<img src="../assets/dashboard/widgets/graphic-floor-plan.png" alt="Floorplan Graphic Widget" height="150">
</p>

## Notification Widgets

![Notification Table Widget](../assets/dashboard/widgets/notifications-table.png)

Shows notifications, like the Notifications page.
Supports filtering notifications using any query normally supported by the Notifications page.

## Occupancy Widgets

### Occupancy People Count Widget

![Occupancy People Count Widget](../assets/dashboard/widgets/occupancy-people-count.png)

Shows the occupancy os a single device, with an optional maximum occupancy limit.

### Occupancy People Count History Widget

![Occupancy People Count History Widget](../assets/dashboard/widgets/occupancy-people-count-history.png)

Show the people count for a single device over time.

### Occupancy History Widget

![Occupancy History Widget](../assets/dashboard/widgets/occupancy-history.png)

An older version of the [Occupancy People Count History Widget](#occupancy-people-count-history-widget)
that shows historical occupancy data and a summary.

## Security Widgets

### Security Events Widget

![Security Events Widget](../assets/dashboard/widgets/security-events.png)

Shows access control events for a single device, such as door access or security system events.