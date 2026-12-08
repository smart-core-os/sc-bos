import {DAY, HOUR, MINUTE} from '@/util/date.js';

/**
 * @typedef {Object} Interval
 * @property {string} id - used in config, e.g. '15m'
 * @property {string} title
 * @property {string} per - for labels like "kWh per hour"
 * @property {'minute'|'hour'|'day'|'month'} unit
 * @property {number} step
 * @property {number} approxMs - roughly how long one interval is, for counting how many fit in a range
 */

/** @type {Interval[]} */
export const intervals = [
  {id: '1m', title: '1 minute', per: 'per minute', unit: 'minute', step: 1, approxMs: MINUTE},
  {id: '5m', title: '5 minutes', per: 'per 5 minutes', unit: 'minute', step: 5, approxMs: 5 * MINUTE},
  {id: '15m', title: '15 minutes', per: 'per 15 minutes', unit: 'minute', step: 15, approxMs: 15 * MINUTE},
  {id: '1h', title: 'Hourly', per: 'per hour', unit: 'hour', step: 1, approxMs: HOUR},
  {id: '1d', title: 'Daily', per: 'per day', unit: 'day', step: 1, approxMs: DAY},
  {id: '1M', title: 'Monthly', per: 'per month', unit: 'month', step: 1, approxMs: 30 * DAY},
];

// More points than this per meter makes the chart slow to draw and impossible to read.
// It still allows a week at 5 minutes, two days at 1 minute or a month at 15 minutes.
export const MAX_INTERVALS = 3000;

/**
 * @param {string} id
 * @return {Interval|undefined}
 */
export function findInterval(id) {
  return intervals.find(i => i.id === id);
}

/**
 * The interval used when the user hasn't picked one, matching what useDateScale picks for other charts.
 *
 * @param {number} rangeMs
 * @return {Interval}
 */
export function defaultInterval(rangeMs) {
  if (rangeMs <= 12 * HOUR) return findInterval('5m');
  if (rangeMs <= 3 * DAY) return findInterval('1h');
  if (rangeMs <= 60 * DAY) return findInterval('1d');
  return findInterval('1M');
}

/**
 * Whether interval would split rangeMs into a sensible number of points: about one or more, and at most MAX_INTERVALS.
 * One point is allowed so a whole day or month can be totalled, e.g. for export.
 *
 * @param {Interval} interval
 * @param {number} rangeMs
 * @return {boolean}
 */
export function intervalFits(interval, rangeMs) {
  const n = rangeMs / interval.approxMs;
  return n > 0.5 && n <= MAX_INTERVALS;
}
