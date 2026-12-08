<template>
  <v-card class="d-flex flex-column register-history">
    <v-toolbar color="transparent" class="flex-0-0">
      <v-toolbar-title class="text-h4">{{ props.title }}</v-toolbar-title>
      <v-btn variant="tonal"
             prepend-icon="mdi-download"
             text="Export CSV"
             :disabled="!canExport"
             @click="onExportClick"
             v-tooltip:bottom="'Download the charted values, one row per interval and one column per meter shown'"/>
    </v-toolbar>

    <div class="controls d-flex flex-wrap align-center ga-3 mb-3">
      <v-select v-model="registerId"
                :items="registerItems"
                label="Register"
                density="compact"
                variant="outlined"
                hide-details
                class="control-register"/>
      <meter-chooser v-model="names" :trait="selectedRegister.trait" :titles="titles" class="control-meters"/>
      <v-menu :close-on-content-click="false" location="bottom end">
        <template #activator="{props: menuProps}">
          <v-btn v-bind="menuProps"
                 variant="outlined"
                 prepend-icon="mdi-calendar-range"
                 :text="rangeText"
                 class="control-range"/>
        </template>
        <v-card min-width="24em">
          <v-list density="compact">
            <period-chooser-rows v-model:start="_start" v-model:end="_end" v-model:offset="_offset"/>
          </v-list>
        </v-card>
      </v-menu>
      <v-select v-model="intervalId"
                :items="intervalItems"
                label="Interval"
                density="compact"
                variant="outlined"
                hide-details
                class="control-interval"/>
    </div>

    <v-alert v-if="prunedNote" type="info" variant="tonal" density="compact" closable class="mb-3"
             @click:close="prunedNote = ''">
      {{ prunedNote }}
    </v-alert>
    <v-alert v-if="slowWarning" type="warning" variant="tonal" density="compact" class="mb-3">
      Long ranges are slow to load. Pick a shorter range, a longer interval or fewer meters for a quicker chart.
    </v-alert>
    <v-alert v-if="mixedUnits" type="info" variant="tonal" density="compact" class="mb-3">
      The selected meters record in different units, so each line is labelled with its own unit.
    </v-alert>
    <v-alert v-if="failedTitles.length > 0" type="error" variant="tonal" density="compact" class="mb-3">
      Couldn't load history for {{ failedTitles.join(', ') }}.
    </v-alert>

    <div class="progress mb-1">
      <v-progress-linear v-if="loading"
                         :model-value="progress ?? undefined"
                         :indeterminate="progress === null"
                         color="primary"
                         rounded/>
      <div v-if="loading" class="text-caption text-medium-emphasis mt-1">{{ progressText }}</div>
    </div>

    <div class="chart__container flex-1-1">
      <!-- Absolutely positioned so the canvas size can't feed back into the container size: Chart.js sizes the
           canvas from its container, and a container sized by its content then grows forever. -->
      <div class="chart__canvas">
        <line-chart :options="chartOptions" :data="chartData" :plugins="[vueLegendPlugin]"/>
      </div>
      <div v-if="names.length === 0" class="chart__overlay text-medium-emphasis">
        Pick one or more meters to chart their {{ registerPhrase }}.
      </div>
      <div v-else-if="showNoData" class="chart__overlay">
        <no-data-graphic class="no-data-graphic"/>
      </div>
    </div>

    <div v-if="legendItems.length > 0" class="legend d-flex flex-wrap ga-2 mt-3">
      <v-chip v-for="item in legendItems"
              :key="item.datasetIndex"
              :variant="item.hidden ? 'outlined' : 'tonal'"
              size="small"
              @click="item.onClick(item.hidden)">
        <template #prepend>
          <span class="legend__swatch mr-2" :style="{backgroundColor: item.hidden ? 'transparent' : item.bgColor, borderColor: item.bgColor}"/>
        </template>
        {{ item.text }}
      </v-chip>
    </div>

    <chart-tooltip :data="tooltipData"
                   :edges="edges"
                   :tick-unit="tooltipUnit"
                   :format-value="formatTooltipValue"/>
  </v-card>
</template>

<script setup>
import {listDevices} from '@/api/ui/devices.js';
import ChartTooltip from '@/components/charts/ChartTooltip.vue';
import {useDateScale} from '@/components/charts/date.js';
import {useExternalTooltip, useVueLegendPlugin} from '@/components/charts/plugins.js';
import {defineChartOptions} from '@/components/charts/util.js';
import PeriodChooserRows from '@/components/PeriodChooserRows.vue';
import {usePeriod} from '@/composables/time.js';
import NoDataGraphic from '@/dynamic/widgets/general/no-data-in-date-range.svg';
import {defaultInterval, findInterval, intervalFits, intervals} from '@/dynamic/widgets/history/intervals.js';
import MeterChooser from '@/dynamic/widgets/history/MeterChooser.vue';
import {findRegister, registers} from '@/dynamic/widgets/history/registers.js';
import {useRegisterSeries} from '@/dynamic/widgets/history/series.js';
import {PAGE_SIZE} from '@/dynamic/widgets/history/useHistoryBuckets.js';
import {downloadCSVRows} from '@/util/downloadCSV.js';
import {DAY, MINUTE} from '@/util/date.js';
import {useLocalProp} from '@/util/vue.js';
import {Chart as ChartJS, Legend, LinearScale, LineElement, PointElement, TimeScale, Title, Tooltip} from 'chart.js';
import 'chartjs-adapter-date-fns';
import {format, isSameDay, startOfDay, startOfYear} from 'date-fns';
import {computed, ref, toRef, watch} from 'vue';
import {Line as LineChart} from 'vue-chartjs';
import * as vColors from 'vuetify/util/colors';

ChartJS.register(Title, Tooltip, LineElement, LinearScale, PointElement, TimeScale, Legend);

const props = defineProps({
  title: {
    type: String,
    default: 'Meter history',
  },
  // Meters selected when the page opens; users can change them.
  names: {
    type: Array, // of string
    default: () => [],
  },
  // The register selected when the page opens, one of the ids in registers.js, e.g. 'meter.usage'.
  register: {
    type: String,
    default: 'meter.usage',
  },
  start: {
    type: [String, Number, Date],
    default: 'day', // 'month', 'day', etc. meaning 'start of <day>' or a Date-like object
  },
  end: {
    type: [String, Number, Date],
    default: 'day', // 'month', 'day', etc. meaning 'end of <day>' or a Date-like object
  },
  offset: {
    type: [Number, String],
    default: 0, // when start/end is 'month', 'day', etc. offset that value into the past, like 'last month'
  },
  // An interval id from intervals.js, e.g. '15m', or 'auto' to pick one from the length of the range.
  interval: {
    type: String,
    default: 'auto',
  },
  minChartHeight: {
    type: [String, Number],
    default: '400px',
  },
});

// Loads expected to need more history requests than this get a warning. At one-minute logging a page (1,000 records) is
// about 17 hours, so for an instantaneous register this is about six weeks of one meter, or three weeks of two.
const SLOW_REQUESTS = 60;

// --- register

// a heading before each group, so the list of registers stays easy to scan
const registerItems = registers.flatMap((r, i) => {
  const item = {title: r.title, value: r.id};
  if (r.group === registers[i - 1]?.group) return [item];
  return [{type: 'subheader', title: r.group}, item];
});
const registerId = useLocalProp(toRef(props, 'register'));
const selectedRegister = computed(() => findRegister(registerId.value) ?? registers[0]);
// The register's title mid-sentence: 'Current (L1)' becomes 'current (L1)', keeping the phase's capital.
const registerPhrase = computed(() => {
  const t = selectedRegister.value.title;
  return t.charAt(0).toLowerCase() + t.slice(1);
});

// --- meters

const names = useLocalProp(computed(() => (props.names ?? []).map(n => typeof n === 'object' ? n.name : n)));
const titles = computed(() => Object.fromEntries(Object.values(series).map(s => [s.name, s.title])));

// Switching to a register of the other trait sets aside meters that don't have it, rather than showing them as
// failures. Switching back to a register they have brings them back.
const prunedNote = ref('');
const setAside = ref(/** @type {string[]} */ []);
const knownTitles = {}; // titles of meters set aside, whose series (and so titles) have gone
watch(() => selectedRegister.value.trait, async (trait) => {
  const current = names.value;
  const candidates = [...current, ...setAside.value.filter(n => !current.includes(n))];
  if (candidates.length === 0) return;
  try {
    const res = await listDevices({
      query: {
        conditionsList: [
          {field: 'name', stringIn: {stringsList: candidates}},
          {field: 'metadata.traits.name', stringEqual: trait},
        ]
      },
      pageSize: candidates.length,
    });
    if (selectedRegister.value.trait !== trait) return; // switched again while asking
    const keep = new Set(res.devicesList.map(d => d.name));
    const dropped = current.filter(n => !keep.has(n));
    const restored = candidates.filter(n => keep.has(n) && !current.includes(n));
    for (const n of dropped) knownTitles[n] = titles.value[n] ?? n;
    setAside.value = candidates.filter(n => !keep.has(n));
    if (dropped.length === 0 && restored.length === 0) return;
    names.value = candidates.filter(n => keep.has(n));
    const list = (ns) => ns.map(n => titles.value[n] ?? knownTitles[n] ?? n).join(', ');
    const notes = [];
    if (dropped.length > 0) {
      notes.push(`Set aside ${list(dropped)}: ${registerPhrase.value} isn't recorded for ` +
          `${dropped.length === 1 ? 'it' : 'them'}.`);
    }
    if (restored.length > 0) notes.push(`Brought back ${list(restored)}.`);
    prunedNote.value = notes.join(' ');
  } catch (e) {
    console.warn('failed to check meters for', trait, e?.message ?? e);
  }
});
// Removing a meter by hand forgets any set aside, so they don't come back unasked.
watch(names, (now, before) => {
  if (before && now.length < before.length && setAside.value.length > 0) {
    const removedByHand = before.filter(n => !now.includes(n));
    if (removedByHand.some(n => !setAside.value.includes(n))) setAside.value = [];
  }
});

// --- range and interval

const _start = useLocalProp(toRef(props, 'start'));
const _end = useLocalProp(toRef(props, 'end'));
const _offset = useLocalProp(toRef(props, 'offset'));
const {start: rangeStart, end: rangeEnd} = usePeriod(_start, _end, _offset);
const rangeMs = computed(() => {
  if (!rangeStart.value || !rangeEnd.value) return 0;
  return rangeEnd.value.getTime() - rangeStart.value.getTime();
});
const rangeText = computed(() => {
  const s = rangeStart.value, e = rangeEnd.value;
  if (!s || !e) return 'Range';
  const last = new Date(e.getTime() - 1); // the end is exclusive
  if (isSameDay(s, last)) return format(s, 'd MMM yyyy');
  return `${format(s, 'd MMM yyyy')} to ${format(last, 'd MMM yyyy')}`;
});

const intervalId = useLocalProp(toRef(props, 'interval'));
const autoInterval = computed(() => defaultInterval(rangeMs.value));
const intervalItems = computed(() => [
  {title: `Auto (${autoInterval.value.title.toLowerCase()})`, value: 'auto'},
  ...intervals.map(i => {
    const fits = intervalFits(i, rangeMs.value);
    return {title: i.title, value: i.id, props: {disabled: !fits, subtitle: fits ? undefined : 'Too many or too few points for this range'}};
  }),
]);
// A chosen interval that no longer suits the range (say 1 minute for a year) falls back to auto.
watch([intervalId, rangeMs], ([id, ms]) => {
  if (id === 'auto' || ms === 0) return;
  const i = findInterval(id);
  if (!i || !intervalFits(i, ms)) intervalId.value = 'auto';
}, {immediate: true});
const selectedInterval = computed(() => {
  if (intervalId.value !== 'auto') return findInterval(intervalId.value) ?? autoInterval.value;
  return autoInterval.value;
});

const {edges, pastEdges, tickUnit, startDate, endDate} = useDateScale(_start, _end, _offset,
    () => ({unit: selectedInterval.value.unit, step: selectedInterval.value.step}));

// --- data

const series = useRegisterSeries(names, pastEdges, selectedRegister);
const seriesList = computed(() => names.value.map(n => series[n]).filter(Boolean));

const loading = computed(() => seriesList.value.some(s => s.loading));
const progress = computed(() => {
  let read = 0, total = 0;
  for (const s of seriesList.value) {
    if (s.totalRecords === null) return null; // not every meter has reported how much there is yet
    read += s.recordsRead;
    total += s.totalRecords;
  }
  if (total === 0) return null;
  return Math.min(100, 100 * read / total);
});
const progressText = computed(() => {
  const read = seriesList.value.reduce((acc, s) => acc + s.recordsRead, 0);
  const total = seriesList.value.reduce((acc, s) => acc + (s.totalRecords ?? 0), 0);
  const fmt = new Intl.NumberFormat();
  if (progress.value === null) return `Loading history: ${fmt.format(read)} records read`;
  return `Loading history: ${fmt.format(read)} of ${fmt.format(total)} records`;
});
const failedTitles = computed(() => seriesList.value.filter(s => s.error).map(s => s.title));

// Shown while loading. Each meter's history says how many requests it needs once its first response arrives; until
// then, meters are estimated at one record a minute. History records every change, so a fast-changing source can record
// more than that, which the real count catches.
const slowWarning = computed(() => {
  if (!loading.value || !rangeStart.value || !rangeEnd.value) return false;
  const end = Math.min(rangeEnd.value.getTime(), Date.now());
  const minutes = Math.max(0, (end - rangeStart.value.getTime()) / MINUTE);
  let estimate = Math.ceil(minutes / PAGE_SIZE);
  if (selectedRegister.value.source.mode === 'delta') {
    // cumulative registers read one reading per interval when that's fewer requests than reading every page
    estimate = Math.min(estimate, pastEdges.value.length + 1);
  }
  const total = seriesList.value.reduce((acc, s) => acc + (s.requests ?? estimate), 0);
  return total > SLOW_REQUESTS;
});

const units = computed(() => [...new Set(seriesList.value.map(s => s.unit))]);
const mixedUnits = computed(() => units.value.length > 1);
const axisUnit = computed(() => mixedUnits.value ? '' : (units.value[0] ?? selectedRegister.value.unit ?? ''));
const axisTitle = computed(() => {
  const r = selectedRegister.value;
  const per = r.source.mode === 'delta' ? ` ${selectedInterval.value.per}` : '';
  const unit = axisUnit.value ? ` (${axisUnit.value})` : '';
  return `${r.title}${per}${unit}`;
});

// More colours than the theme plugin's five, so up to a dozen meters stay distinguishable.
const palette = [
  vColors.blue.base, vColors.green.base, vColors.orange.base, vColors.purple.lighten1, vColors.red.base,
  vColors.cyan.base, vColors.yellow.base, vColors.pink.lighten1, vColors.lime.base, vColors.teal.lighten2,
  vColors.indigo.lighten2, vColors.brown.lighten1,
];

const chartData = computed(() => {
  const xs = pastEdges.value.slice(0, -1);
  const datasets = seriesList.value.map((s, i) => {
    const color = palette[i % palette.length];
    const values = s.values ?? [];
    return {
      label: mixedUnits.value && s.unit ? `${s.title} (${s.unit})` : s.title,
      data: xs.map((x, j) => ({x, y: values[j] ?? null})),
      borderColor: color,
      backgroundColor: color + '80',
      borderWidth: 1.5,
      pointRadius: xs.length > 200 ? 0 : 2,
      pointHoverRadius: 4,
      // A gap is an interval with nothing recorded: with a history maxInterval shorter than the interval, the meter
      // couldn't be read then. Joining the points either side would hide that.
      spanGaps: false,
      _unit: s.unit,
      _name: s.name,
    };
  });
  return {labels: edges.value.slice(0, -1), datasets};
});

const hasData = computed(() => chartData.value.datasets.some(ds => ds.data.some(p => p.y !== null)));
const showNoData = computed(() => !hasData.value && !loading.value);

// --- chart

const {legendItems, vueLegendPlugin} = useVueLegendPlugin();
const {external: tooltipExternal, data: tooltipData} = useExternalTooltip();
// Sub-day intervals show the date as well as the time, unless the whole range is within a day.
const tooltipUnit = computed(() => ['minute', 'hour'].includes(selectedInterval.value.unit) ? 'minute' : selectedInterval.value.unit);
// Not usageToString: its one decimal place turns a 0.92 power factor into 0.9 and a minute's 0.25 kWh into 0.2.
const valueFormat = new Intl.NumberFormat(undefined, {maximumSignificantDigits: 4});
const wholeFormat = new Intl.NumberFormat(undefined, {maximumFractionDigits: 0});
const formatTooltipValue = (y, dp) => {
  if (y === null || y === undefined) return '-';
  const unit = dp?.dataset?._unit ?? axisUnit.value;
  const str = Math.abs(y) >= 1000 ? wholeFormat.format(y) : valueFormat.format(y);
  return unit ? `${str} ${unit}` : str;
};

const chartOptions = computed(() => {
  return /** @type {import('chart.js').ChartOptions} */ defineChartOptions({
    responsive: true,
    maintainAspectRatio: false,
    animation: false,
    interaction: {
      mode: 'index',
      intersect: false,
    },
    plugins: {
      tooltip: {
        enabled: false,
        external: tooltipExternal,
      },
      legend: {
        display: false, // drawn by vue below the chart
      },
    },
    scales: {
      y: {
        title: {
          display: true,
          text: axisTitle.value,
          color: 'rgba(255, 255, 255, 0.7)',
        },
        border: {display: false},
        grid: {
          color(ctx) {
            if (ctx.tick.value === 0) return 'rgba(255, 255, 255, 0.25)';
            return 'rgba(255, 255, 255, 0.08)';
          },
          drawTicks: false,
        },
        ticks: {
          color: 'rgba(255, 255, 255, 0.9)',
          padding: 8,
        },
      },
      x: {
        type: 'time',
        min: startDate.value,
        max: endDate.value,
        border: {display: false},
        grid: {display: false},
        ticks: {
          maxTicksLimit: 11,
          includeBounds: true,
          callback(value) {
            const unit = tickUnit.value;
            if (unit === 'month' && value === startOfYear(value).getTime()) return this.format(value, this.options.time.displayFormats['year']);
            if (unit === 'hour' && value === startOfDay(value).getTime()) return this.format(value, this.options.time.displayFormats['day']);
            return this.format(value);
          },
          color: 'rgba(255, 255, 255, 0.9)',
          padding: 8,
          maxRotation: 0,
        },
        time: {
          unit: tickUnit.value,
          displayFormats: {
            // the axis only uses minutes for ranges up to 12 hours; the tooltip uses them for any sub-day interval
            minute: rangeMs.value <= DAY ? 'H:mm' : 'd MMM H:mm',
            hour: 'H:mm',
            day: 'd MMM',
            month: 'MMM yyyy',
          },
        },
      },
    },
  });
});

// --- export

const canExport = computed(() => names.value.length > 0 && !loading.value && hasData.value);
const CSV_TIME = "yyyy-MM-dd'T'HH:mm:ssxxx";
const csvNumber = (v) => v === null || v === undefined ? '' : String(Math.round(v * 1e4) / 1e4);
const slug = (s) => (s ?? '').toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
const onExportClick = () => {
  const r = selectedRegister.value;
  // Only the lines shown on the chart: hiding a meter in the legend leaves it out of the export too.
  const hidden = new Set(legendItems.value.filter(item => item.hidden).map(item => item.datasetIndex));
  const list = seriesList.value.filter((_, i) => !hidden.has(i));
  const xs = pastEdges.value;
  const header = ['Start', 'End', ...list.map(s => {
    const per = r.source.mode === 'delta' ? ` ${selectedInterval.value.per}` : '';
    return `${s.title}: ${r.title}${per}${s.unit ? ` (${s.unit})` : ''}`;
  })];
  const rows = [header];
  for (let i = 0; i < xs.length - 1; i++) {
    rows.push([
      // with the UTC offset, so the repeated hour when the clocks go back isn't two identical rows
      format(xs[i], CSV_TIME),
      format(xs[i + 1], CSV_TIME),
      ...list.map(s => csvNumber(s.values?.[i])),
    ]);
  }
  const from = format(rangeStart.value, 'yyyyMMdd');
  const to = format(new Date(rangeEnd.value.getTime() - 1), 'yyyyMMdd');
  downloadCSVRows(`${slug(props.title) || 'meter-history'}_${slug(r.id)}_${selectedInterval.value.id}_${from}-${to}.csv`, rows);
};
</script>

<style scoped lang="scss">
.register-history {
  padding: 16px 24px;
}

.control-register {
  flex: 0 0 16em;
}

.control-meters {
  flex: 1 1 20em;
}

.control-interval {
  flex: 0 0 15em;
}

.progress {
  min-height: 1.75em;
}

.chart__container {
  min-height: v-bind(minChartHeight);
  position: relative;
}

.chart__canvas {
  position: absolute;
  inset: 0;
}

.chart__overlay {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.legend__swatch {
  display: inline-block;
  width: 0.75em;
  height: 0.75em;
  border-radius: 50%;
  border: 2px solid;
}
</style>
