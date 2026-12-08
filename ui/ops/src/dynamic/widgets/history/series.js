import {useHistoryBuckets} from '@/dynamic/widgets/history/useHistoryBuckets.js';
import {useDescribeMeterReading} from '@/traits/meter/meter.js';
import {usePullMetadata} from '@/traits/metadata/metadata.js';
import {computed, effectScope, reactive, toValue, watch} from 'vue';

/**
 * @typedef {import('./useHistoryBuckets.js').HistoryBuckets & {
 *   name: string,
 *   title: import('vue').ComputedRef<string>,
 *   unit: import('vue').ComputedRef<string>,
 *   stop: function():void
 * }} RegisterSeries
 */

/**
 * Charts one register for each named device.
 * Series are added and removed as names are, so adding a meter doesn't reload the others.
 *
 * @param {import('vue').MaybeRefOrGetter<string[]>} names
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges
 * @param {import('vue').MaybeRefOrGetter<import('./registers.js').Register|null|undefined>} register
 * @return {import('vue').Reactive<Record<string, RegisterSeries>>}
 */
export function useRegisterSeries(names, edges, register) {
  const res = reactive({});
  const source = computed(() => toValue(register)?.source ?? null);

  watch(() => toValue(names), (names) => {
    const toStop = {...res};
    for (const name of names ?? []) {
      if (res[name]) {
        delete toStop[name];
        continue;
      }
      const scope = effectScope();
      scope.run(() => {
        const buckets = useHistoryBuckets(name, edges, source);
        const {value: md} = usePullMetadata(name);
        const title = computed(() => md.value?.appearance?.title || name);
        // Meter units vary by device (kWh, m³), so ask the device; other registers have a fixed unit.
        const {response: support} = useDescribeMeterReading(() => toValue(register)?.unitFrom ? name : null);
        const unit = computed(() => {
          const r = toValue(register);
          if (!r) return '';
          if (!r.unitFrom) return r.unit ?? '';
          // Devices that don't say what unit they produce in use the usage unit, as traits/meter/meter.js does.
          return support.value?.[r.unitFrom] || support.value?.usageUnit || '';
        });
        res[name] = {name, title, unit, ...buckets, stop: () => scope.stop()};
      });
    }
    for (const [name, {stop}] of Object.entries(toStop)) {
      stop();
      delete res[name];
    }
  }, {immediate: true});

  return res;
}
