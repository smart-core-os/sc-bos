import {timestampToDate} from '@/api/convpb.js';
import {onScopeDispose, ref, shallowRef, toValue, watch} from 'vue';

/**
 * How the records in a bucket become the bucket's value.
 *
 * - mean: the average of every value in the bucket, for instantaneous readings like power or voltage.
 * - max: the largest value in the bucket.
 * - delta: how much a cumulative reading (like a meter's usage) went up during the bucket.
 *
 * @typedef {'mean'|'max'|'delta'} BucketMode
 */

/**
 * @typedef {Object} HistorySource
 * @property {function(Object): Promise<Object>} list - a List<Trait>History call, e.g. listMeterReadingHistory
 * @property {string} recordsKey - the response property holding the records, e.g. 'meterReadingRecordsList'
 * @property {function(Object): (number|null|undefined)} select - picks the value from one record
 * @property {BucketMode} mode
 */

/**
 * @typedef {Object} HistoryBuckets
 * @property {import('vue').ShallowRef<(number|null)[]>} values - one value per pair of edges, null if there was no data
 * @property {import('vue').Ref<boolean>} loading
 * @property {import('vue').Ref<number>} recordsRead
 * @property {import('vue').Ref<number|null>} totalRecords - records to read, as reported by the server; null until known
 * @property {import('vue').Ref<number|null>} requests - requests the current load makes; null until known
 * @property {import('vue').Ref<Error|null>} error
 */

/** History is listed this many records at a time. */
export const PAGE_SIZE = 1000;

/**
 * Reads the history records between the first and last edge and summarises them into one value per pair of edges.
 * values[i] summarises the records between edges[i] (inclusive) and edges[i+1] (exclusive).
 *
 * Pages are read newest first and values update after each page, so charts fill in as data arrives.
 * Only running totals are kept per bucket, never the raw records, so long ranges of one-minute data don't sit in memory.
 *
 * When edges only gain new edges at the end (as happens when a range includes now and time passes an edge), only the
 * new buckets are read; the existing values are kept rather than reloaded.
 *
 * Cumulative (delta) sources don't need every record: when there are fewer edges than pages of records, only the last
 * reading in each bucket is read.
 * Every request is bounded at both ends: the server counts the records in the requested period, and an open start
 * would count all the history the device has ever recorded.
 *
 * @param {import('vue').MaybeRefOrGetter<string|null|undefined>} name
 * @param {import('vue').MaybeRefOrGetter<Date[]>} edges - ascending
 * @param {import('vue').MaybeRefOrGetter<HistorySource|null>} source
 * @return {HistoryBuckets}
 */
export function useHistoryBuckets(name, edges, source) {
  const values = shallowRef(/** @type {(number|null)[]} */ []);
  const loading = ref(false);
  const recordsRead = ref(0);
  const totalRecords = ref(/** @type {number|null} */ null);
  const requests = ref(/** @type {number|null} */ null);
  const error = ref(/** @type {Error|null} */ null);

  // Runs for the same name and source whose edges only add to the previous run's edges form a chain: each waits for
  // the one before and reads only the buckets it adds, so a load still running when time passes an edge carries on.
  // Any other change cancels the chain, and the new run starts straight away.
  let chain = {cancelled: false};
  onScopeDispose(() => chain.cancelled = true);
  let latest = /** @type {{name: string, source: HistorySource, edges: Date[], result: Promise<Accumulator|null>}|null} */ null;
  // Buckets the latest run has. Older runs in the chain publish this many values too, padded with nulls, because
  // callers like energy/chart.js index into values by edge without checking.
  let buckets = 0;
  const publish = (acc) => {
    const v = acc.values();
    while (v.length < buckets) v.push(null);
    values.value = v;
  };

  /**
   * @param {{name: string, source: HistorySource, edges: Date[]}} run
   * @param {{edges: Date[], result: Promise<Accumulator|null>}|null} prev - the run this one extends, if any
   * @param {{cancelled: boolean}} chain
   * @return {Promise<Accumulator|null>} - what was read, or null if the run failed or was cancelled
   */
  const load = async (run, prev, chain) => {
    const {name, source, edges} = run;
    const n = Math.max(0, edges.length - 1);
    const stale = () => chain.cancelled;
    let acc = null;
    let from = 0; // the first bucket to read
    if (prev) {
      const base = await prev.result;
      if (stale()) return null;
      if (base) {
        acc = base.extend(edges);
        from = prev.edges.length - 1;
      }
    }
    if (!acc) {
      acc = newAccumulator(edges, source?.mode);
      recordsRead.value = 0;
      totalRecords.value = null;
    }
    requests.value = null;
    error.value = null;
    publish(acc);
    if (!name || !source || n === 0) {
      if (latest === run) loading.value = false;
      return null;
    }
    if (from >= n) {
      if (latest === run) loading.value = false;
      return acc;
    }

    const period = {startTime: edges[from], endTime: edges[n]};
    const prevTotal = from > 0 ? totalRecords.value ?? 0 : 0;
    loading.value = true;
    try {
      let readEdges = false;
      let baseline = null;
      if (source.mode === 'delta') {
        // Ask for one record first: the response says how many there are, which decides how to read them.
        const probe = await source.list({name, period, pageSize: 1});
        if (stale()) return null;
        const reads = (from === 0 ? 2 : 0) + n - from; // at most; see readAtEdges
        const pages = Math.ceil((probe.totalSize ?? 0) / PAGE_SIZE);
        readEdges = reads < pages;
        requests.value = readEdges ? reads : pages;
        if (readEdges) {
          totalRecords.value = prevTotal + reads;
          const ok = await readAtEdges(name, edges, from, source, acc, () => {
            recordsRead.value++;
            publish(acc);
          }, stale);
          if (!ok) return null;
        } else if (from === 0) {
          // The reading before the range is the baseline for the first bucket's usage. It's applied once every page is
          // read: pages arrive newest first, and with a baseline the buckets not read yet would chart as 0 until then.
          baseline = await lastBefore(name, edges, source);
          if (stale()) return null;
        }
      }
      if (!readEdges) {
        const req = {name, period, pageSize: PAGE_SIZE, orderBy: 'record_time DESC', pageToken: ''};
        do {
          const res = await source.list(req);
          if (stale()) return null;
          const records = res[source.recordsKey] ?? [];
          acc.add(records, source.select);
          if (!req.pageToken) {
            totalRecords.value = prevTotal + (res.totalSize ?? records.length);
            requests.value ??= Math.ceil((res.totalSize ?? 0) / PAGE_SIZE);
          }
          recordsRead.value += records.length;
          publish(acc);
          req.pageToken = res.nextPageToken;
        } while (req.pageToken);
        if (baseline !== null) {
          acc.setBaseline(baseline);
          publish(acc);
        }
      }
      return acc;
    } catch (e) {
      if (stale()) return null;
      error.value = e;
      console.warn('failed to list history for', name, ':', e?.message ?? e);
      return null;
    } finally {
      if (!stale() && latest === run) loading.value = false;
    }
  };

  watch(() => ({name: toValue(name), edges: toValue(edges) ?? [], source: toValue(source)}), (job) => {
    const {name, edges, source} = job;
    const prev = latest;
    const extending = prev && name && prev.name === name && prev.source === source && startsWith(edges, prev.edges);
    if (!extending) {
      chain.cancelled = true;
      chain = {cancelled: false};
    }
    buckets = Math.max(0, edges.length - 1);
    const run = {name, source, edges, result: null};
    latest = run;
    run.result = load(run, extending ? prev : null, chain);
  }, {immediate: true});

  return {values, loading, recordsRead, totalRecords, requests, error};
}

/**
 * @param {Date[]} edges
 * @param {Date[]} prefix
 * @return {boolean} - whether edges begins with every edge in prefix
 */
function startsWith(edges, prefix) {
  if (prefix.length < 2 || prefix.length > edges.length) return false;
  return prefix.every((e, i) => e.getTime() === edges[i].getTime());
}

// How far before the range lastBefore looks, at least: one interval, but no less than this.
const BASELINE_WINDOW_MS = 60 * 60 * 1000;

/**
 * Returns the selected value of the last record shortly before edges[0], or null if there isn't one.
 * It looks back one interval (or BASELINE_WINDOW_MS if longer); a meter quiet for longer than that has no baseline, and
 * its first bucket with data is measured from that bucket's own oldest reading instead.
 *
 * @param {string} name
 * @param {Date[]} edges
 * @param {HistorySource} source
 * @return {Promise<number|null>}
 */
async function lastBefore(name, edges, source) {
  const window = Math.max(BASELINE_WINDOW_MS, edges[1].getTime() - edges[0].getTime());
  const period = {startTime: new Date(edges[0].getTime() - window), endTime: edges[0]};
  const res = await source.list({name, period, pageSize: 1, orderBy: 'record_time DESC'});
  const record = res[source.recordsKey]?.[0];
  if (!record) return null;
  return source.select(record) ?? null;
}

/**
 * Reads the last reading before each edge from `from` onwards and records each as the newest reading of the bucket
 * before that edge. Only for delta sources, whose bucket values only need the newest reading in each bucket.
 * When reading from the first bucket it also reads the reading before the range (the baseline) and, if there isn't one,
 * the first reading in the range, which measures the first bucket with data: up to n - from + 2 reads in all.
 *
 * @param {string} name
 * @param {Date[]} edges
 * @param {number} from - first bucket to read
 * @param {HistorySource} source
 * @param {Accumulator} acc
 * @param {function(): void} onRead
 * @param {function(): boolean} stale
 * @return {Promise<boolean>} - false if the run went stale
 */
async function readAtEdges(name, edges, from, source, acc, onRead, stale) {
  let baseline = null;
  if (from === 0) {
    baseline = await lastBefore(name, edges, source);
    if (stale()) return false;
    acc.setBaseline(baseline);
    onRead();
  }
  for (let i = from + 1; i < edges.length; i++) {
    const period = {startTime: edges[i - 1], endTime: edges[i]};
    const res = await source.list({name, period, pageSize: 1, orderBy: 'record_time DESC'});
    if (stale()) return false;
    const record = res[source.recordsKey]?.[0];
    if (record) acc.setNewest(i - 1, source.select(record));
    onRead();
  }
  if (from === 0 && baseline === null) {
    const period = {startTime: edges[0], endTime: edges[edges.length - 1]};
    const res = await source.list({name, period, pageSize: 1, orderBy: 'record_time ASC'});
    if (stale()) return false;
    // The newest reading of its bucket is already known, so this only sets the bucket's oldest reading.
    acc.add(res[source.recordsKey] ?? [], source.select);
    onRead();
  }
  return true;
}

/**
 * Returns which bucket each record time falls in, given records arrive newest first.
 *
 * @param {Date[]} edges
 * @return {function(number): number} - bucket index, -1 if before the first edge, or edges.length-1 if after the last
 */
function newBucketFinder(edges) {
  const times = edges.map(e => e.getTime());
  let idx = times.length - 2;
  return (t) => {
    if (t >= times[times.length - 1]) return times.length - 1;
    while (idx >= 0 && t < times[idx]) idx--;
    return idx;
  };
}

/**
 * @typedef {Object} Accumulator
 * @property {function(Object[], function(Object): (number|null|undefined)): void} add - records must be newest first,
 *   and each call's records older than the previous call's
 * @property {function(number|null): void} setBaseline - delta only: the reading before the first edge
 * @property {function(number, number|null|undefined): void} setNewest - delta only: the newest reading in a bucket
 * @property {function(Date[]): Accumulator} extend - a copy for edges that add to this accumulator's edges
 * @property {function(): (number|null)[]} values
 */

/**
 * @param {Date[]} edges
 * @param {BucketMode} mode
 * @param {{a: (number|null)[], b: (number|null)[], baseline: number|null}} [init]
 * @return {Accumulator}
 */
function newAccumulator(edges, mode, init) {
  const n = Math.max(0, edges.length - 1);
  // mean: a = sum, b = count. max: a = max. delta: a = newest value, b = oldest value.
  const a = new Array(n).fill(null);
  const b = new Array(n).fill(null);
  let baseline = init?.baseline ?? null;
  if (init) {
    for (let i = 0; i < init.a.length && i < n; i++) {
      a[i] = init.a[i];
      b[i] = init.b[i];
    }
  }

  const addValue = (i, v) => {
    switch (mode) {
      case 'mean':
        a[i] = (a[i] ?? 0) + v;
        b[i] = (b[i] ?? 0) + 1;
        break;
      case 'max':
        if (a[i] === null || v > a[i]) a[i] = v;
        break;
      case 'delta':
        if (a[i] === null) a[i] = v; // records are newest first, so the first one seen is the newest
        b[i] = v;
        break;
    }
  };

  return {
    add(records, select) {
      const findBucket = newBucketFinder(edges);
      for (const record of records) {
        const t = timestampToDate(record.recordTime).getTime();
        const i = findBucket(t);
        if (i < 0) break; // older than the first edge, as are all the records after it
        if (i >= n) continue; // newer than the last edge
        const v = select(record);
        if (v === null || v === undefined || Number.isNaN(v)) continue;
        addValue(i, v);
      }
    },
    setBaseline(v) {
      baseline = v ?? null;
    },
    setNewest(i, v) {
      if (v === null || v === undefined || Number.isNaN(v)) return;
      a[i] = v;
    },
    extend(newEdges) {
      return newAccumulator(newEdges, mode, {a, b, baseline});
    },
    values() {
      switch (mode) {
        case 'mean':
          return a.map((sum, i) => sum === null ? null : sum / b[i]);
        case 'max':
          return a.slice();
        case 'delta':
          return deltas(a, b, baseline);
      }
      return new Array(n).fill(null);
    }
  };
}

/**
 * Turns the newest and oldest cumulative reading in each bucket into how much the reading went up in that bucket.
 *
 * Each bucket is measured from the newest reading of the closest earlier bucket that has data, so usage while the meter
 * couldn't be read lands in the first bucket after rather than being lost. The first bucket is measured from baseline,
 * the last reading before the range, or failing that from its own oldest reading.
 *
 * A bucket with no readings is null. That reads as "the meter couldn't be read" only when the history automation
 * records unchanged readings too (its maxInterval is shorter than the bucket); otherwise an idle meter also leaves gaps.
 *
 * A drop means the meter was reset (or replaced), so the bucket counts from zero: its value is its newest reading.
 *
 * @param {(number|null)[]} newest
 * @param {(number|null)[]} oldest
 * @param {number|null} [baseline]
 * @return {(number|null)[]}
 */
export function deltas(newest, oldest, baseline = null) {
  const res = new Array(newest.length).fill(null);
  let prev = baseline;
  for (let i = 0; i < newest.length; i++) {
    if (newest[i] === null) continue;
    const from = prev ?? oldest[i];
    if (from === null) {
      prev = newest[i];
      continue; // nothing to measure this bucket from
    }
    const d = newest[i] - from;
    res[i] = d < 0 ? newest[i] : d;
    prev = newest[i];
  }
  return res;
}
