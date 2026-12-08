
import {isNamedPeriod, previousNamedPeriod, usePastDates, usePeriod} from '@/composables/time.js';
import {DAY, HOUR} from '@/util/date.js';
import {
  eachDayOfInterval,
  eachHourOfInterval,
  eachMinuteOfInterval,
  eachMonthOfInterval,
  eachYearOfInterval
} from 'date-fns';
import {computed, toValue} from 'vue';

/**
 * Given a start and end data, returns a list of edges (or ticks) that can be used to draw a chart.
 * For example, useDateScale('day', 'day', 0) might return [00:00, 01:00, ..., 23:00, 24:00],
 * useDateScale('week', 'week', 0) would return [Mon, Tue, ..., Sun].
 *
 * @param {import('vue').MaybeRefOrGetter<keyof useStartOf | string | number | Date>} start
 * @param {import('vue').MaybeRefOrGetter<keyof useStartOf | string | number | Date>} end
 * @param {import('vue').MaybeRefOrGetter<null | undefined | number | string>} offset
 * @param {import('vue').MaybeRefOrGetter<null | undefined | {unit: 'minute'|'hour'|'day'|'month', step?: number}>} [interval]
 *   - when set, the gap between edges, instead of one chosen from the length of the period
 * @return {{
 *   edges: import('vue').ComputedRef<Date[]>,
 *   pastEdges: import('vue').ComputedRef<Date[]>,
 *   tickUnit: import('vue').ComputedRef<string>,
 *   startDate: import('vue').Ref<Date|null>,
 *   endDate: import('vue').Ref<Date|null>
 * }}
 */
export function useDateScale(start, end, offset, interval) {
  const {start: startDate, end: endDate} = usePeriod(start, end, offset);

  // Returns a named period that should be used for calculating how many ticks between startDate and endDate we should use.
  // For example, if start and end date encompass a single day, then the ticks should be in hours.
  const tickUnit = computed(() => {
    if (isNamedPeriod(toValue(start)) && toValue(start) === toValue(end)) {
      return previousNamedPeriod[toValue(start)] ?? 'year';
    }
    const diff = endDate.value.getTime() - startDate.value.getTime();
    if (diff <= 12 * HOUR) return 'minute';
    if (diff <= 3 * DAY) return 'hour';
    if (diff <= 2 * 30 * DAY) return 'day';
    if (diff <= 5 * 365 * DAY) return 'month';
    return 'year';
  })

  const edges = computed(() => {
    const start = startDate.value;
    const end = endDate.value;
    if (!start || !end || start >= end) return [];

    const _interval = toValue(interval);
    if (_interval) {
      const opts = {step: _interval.step ?? 1};
      const fn = {
        minute: eachMinuteOfInterval,
        hour: eachHourOfInterval,
        day: eachDayOfInterval,
        month: eachMonthOfInterval,
      }[_interval.unit];
      if (fn) return clampEdges(fn({start, end}, opts), start, end);
    }

    // we want to maintain no more than about 60 edges, so we increase the gaps between edges as the range increases
    switch (tickUnit.value) {
      case 'minute':
        return eachMinuteOfInterval({start, end}, {step: 5});
      case 'hour':
        return eachHourOfInterval({start, end});
      case 'day':
        return eachDayOfInterval({start, end});
      case 'month':
        return eachMonthOfInterval({start, end});
      case 'year':
      default: {
        const years = Math.ceil((end.getTime() - start.getTime()) / (365 * DAY));
        return eachYearOfInterval({start, end}, {step: Math.ceil(years / 60)});
      }
    }
  });

  // work out which edges are in the past, these are the ones we want to fetch data for
  const pastEdges = usePastDates(edges);

  return {
    edges, pastEdges,
    tickUnit,
    startDate, endDate
  }
}

/**
 * Makes sure edges start at start and end at end.
 * The eachXOfInterval functions round the first edge down (a monthly interval starting mid-month begins at the start of
 * that month) and stop at the last whole step, so the first and last buckets may be shorter than the rest.
 *
 * @param {Date[]} edges
 * @param {Date} start
 * @param {Date} end
 * @return {Date[]}
 */
function clampEdges(edges, start, end) {
  const res = edges.filter(e => e > start && e < end);
  return [start, ...res, end];
}

/**
 * Returns a date format string suitable for tooltips based on the tick unit.
 *
 * @param {string} tickUnit
 * @return {string}
 */
export function getTooltipDateFormat(tickUnit) {
  switch (tickUnit) {
    case 'minute':
    case 'hour':
      return 'MMM d, h:mm a';
    case 'day':
      return 'MMM d, yyyy';
    case 'month':
      return 'MMM yyyy';
    case 'year':
      return 'yyyy';
    default:
      return 'MMM d, yyyy';
  }
}