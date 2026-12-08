import {getDemand, listElectricDemandHistory} from '@/api/sc/traits/electric.js';
import {useAction} from '@/composables/action.js';
import {useHistoryBuckets} from '@/dynamic/widgets/history/useHistoryBuckets.js';
import {usePullMetadata} from '@/traits/metadata/metadata.js';
import {computed, effectScope, reactive, toValue, watch} from 'vue';

/**
 * Returns the first property name in priorities that exists (and is non-zero) from the first non-null name.
 *
 * @param {import('vue').MaybeRefOrGetter<string[]>} priorities
 * @param {import('vue').MaybeRefOrGetter<string[]>} names
 * @return {import('vue').ComputedRef<string|null>}
 */
export function usePresentMetric(priorities, names) {
  const firstName = computed(() => toValue(names).find(v => Boolean(v)));
  const request = computed(() => {
    const props = toValue(priorities);
    if (props.length <= 1) return null; // no need to fetch if only one property
    const name = firstName.value;
    if (!name) return null;
    return {name}
  })
  const {response} = useAction(request, getDemand)
  return computed(() => {
    const props = toValue(priorities);
    if (props.length === 0) return null;
    if (props.length === 1) return props[0]; // only one property, always return it

    const demand = response.value;
    if (!demand) return null;
    for (const p of props) {
      if (Object.hasOwn(demand, p) && demand[p] && demand[p] !== 0) {
        return p;
      }
    }
    return null
  })
}

export const Units = {
  'current': 'A',
  'realPower': 'kW',
  'apparentPower': 'kVA',
  'reactivePower': 'kVAR',
  'powerFactor': '',
  'voltage': 'V',
  'lineVoltage': 'V',
  'neutralCurrent': 'A',
  'frequency': 'Hz',
}
const div = (v, fac) => {
  if (v === null || v === undefined) return null;
  return v / fac;
}
// These also select from one entry of ElectricDemand.phasesList, whose fields share their names with the totals.
export const selectors = {
  'current': (record) => record?.current,
  'realPower': (record) => div(record?.realPower, 1000),
  'apparentPower': (record) => div(record?.apparentPower, 1000),
  'reactivePower': (record) => div(record?.reactivePower, 1000),
  'powerFactor': (record) => record?.powerFactor,
  'voltage': (record) => record?.voltage,
  'lineVoltage': (record) => record?.lineVoltage,
  'neutralCurrent': (record) => record?.neutralCurrent,
  'frequency': (record) => record?.frequency,
}

/**
 * Returns a summary of the demand for each pair of edges using the given metric.
 * The summary calculation may change depending on the metric being used,
 * though most tend to use and average of records between the edges.
 *
 * @param {import('vue').MaybeRefOrGetter<string>} name
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<string>} metric
 * @return {import('vue').ComputedRef<{x:Date, y:number|null}[]>}
 */
export function useDemand(name, edges, metric) {
  const select = computed(() => {
    const m = toValue(metric);
    if (!m) return null;
    return selectors[m] || null;
  });
  const between = useDemandBetween(name, edges, select, 'mean');
  return computed(() => {
    const _edges = toValue(edges);
    const _between = toValue(between);
    const res = [];
    for (let i = 0; i < _between.length; i++) {
      res.push({x: _edges[i], y: _between[i]});
    }
    return res;
  });
}

/**
 * @typedef {Object} Series
 * @property {import('vue').MaybeRefOrGetter<string>} title
 * @property {import('vue').ComputedRef<{x:Date, y:number|null}[]>} data
 * @property {function():void} stop
 */
/**
 * @typedef {Object} SeriesName
 * @property {string} name
 * @property {string} [title]
 */
/**
 * Returns a reactive object mapping each name to its demand series.
 * Series are added and removed as names are added and removed from the input.
 * Each series contains a title (either from the config, metadata, or the name itself).
 *
 * @param {import('vue').MaybeRefOrGetter<(string|SeriesName)[]>} names
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<string>} metric
 * @return {import('vue').Reactive<Record<string, Series>>}
 */
export function useDemands(names, edges, metric) {
  const res = reactive({});
  watch(() => toValue(names), (names) => {
    const toStop = Object.fromEntries(Object.entries(res)); // clone
    for (const item of names) {
      let name = item;
      let title = undefined;
      if (typeof name === 'object') {
        name = item.name;
        title = item.title;
      }
      if (res[name]) {
        delete toStop[name];
        continue;
      }
      const scope = effectScope();
      scope.run(() => {
        const series = {data: useDemand(name, edges, metric), stop: () => scope.stop()};
        // use the configured title if possible, otherwise get it from the metadata, or just fall back to the name
        if (title) {
          series.title = title;
        } else {
          const {value: md} = usePullMetadata(name);
          series.title = computed(() => {
            const mdTitle = md.value?.appearance?.title;
            if (mdTitle) return mdTitle;
            return name;
          })
        }

        res[name] = series;
      });
    }

    for (const [name, {stop}] of Object.entries(toStop)) {
      stop();
      delete res[name];
    }
  }, {immediate: true});
  return res;
}

/**
 * Returns the peak (maximum) demand for each pair of edges using the given metric.
 * Useful for spotting demand spikes vs the average returned by useDemand.
 *
 * @param {import('vue').MaybeRefOrGetter<string>} name
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<string>} metric
 * @return {import('vue').ComputedRef<{x:Date, y:number|null}[]>}
 */
export function usePeakDemand(name, edges, metric) {
  const select = computed(() => {
    const m = toValue(metric);
    if (!m) return null;
    return selectors[m] || null;
  });
  const between = useDemandBetween(name, edges, select, 'max');
  return computed(() => {
    const _edges = toValue(edges);
    const _between = toValue(between);
    const res = [];
    for (let i = 0; i < _between.length; i++) {
      res.push({x: _edges[i], y: _between[i]});
    }
    return res;
  });
}

/**
 * Returns a reactive object mapping each name to its peak demand series.
 * Peak is the maximum demand sample recorded within each time edge pair.
 *
 * @param {import('vue').MaybeRefOrGetter<(string|SeriesName)[]>} names
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<string>} metric
 * @return {import('vue').Reactive<Record<string, Series>>}
 */
export function usePeakDemands(names, edges, metric) {
  const res = reactive({});
  watch(() => toValue(names), (names) => {
    const toStop = Object.fromEntries(Object.entries(res)); // clone
    for (const item of names) {
      let name = item;
      let title = undefined;
      if (typeof name === 'object') {
        name = item.name;
        title = item.title;
      }
      if (res[name]) {
        delete toStop[name];
        continue;
      }
      const scope = effectScope();
      scope.run(() => {
        const series = {data: usePeakDemand(name, edges, metric), stop: () => scope.stop()};
        if (title) {
          series.title = title;
        } else {
          const {value: md} = usePullMetadata(name);
          series.title = computed(() => {
            const mdTitle = md.value?.appearance?.title;
            if (mdTitle) return mdTitle;
            return name;
          });
        }
        res[name] = series;
      });
    }
    for (const [name, {stop}] of Object.entries(toStop)) {
      stop();
      delete res[name];
    }
  }, {immediate: true});
  return res;
}

/**
 * Returns the average (mode 'mean') or peak (mode 'max') of the selected value for each pair of edges.
 * The result at index i covers records between edges[i] and edges[i+1], and is null if there are none.
 *
 * @param {import('vue').MaybeRefOrGetter<string>} name
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<null|function(import('@smart-core-os/sc-bos-ui-gen/proto/smartcore/bos/electric/v1/electric_pb').ElectricDemand.AsObject):(number|null)>} select
 * @param {'mean'|'max'} mode
 * @return {import('vue').ShallowRef<(number|null)[]>}
 */
function useDemandBetween(name, edges, select, mode) {
  const source = computed(() => {
    const _select = toValue(select);
    if (!_select) return null;
    return {
      list: listElectricDemandHistory,
      recordsKey: 'electricDemandRecordsList',
      select: (record) => _select(record.electricDemand),
      mode,
    };
  });
  return useHistoryBuckets(name, edges, source).values;
}
