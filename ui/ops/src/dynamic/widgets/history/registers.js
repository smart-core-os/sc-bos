import {listElectricDemandHistory} from '@/api/sc/traits/electric.js';
import {listMeterReadingHistory} from '@/api/sc/traits/meter.js';
import {selectors} from '@/dynamic/widgets/energy/demand.js';

export const METER_TRAIT = 'smartcore.bos.Meter';
export const ELECTRIC_TRAIT = 'smartcore.traits.Electric';

/**
 * A register is one field of a trait that history records and the history page can chart.
 *
 * Instantaneous registers (power, current, ...) chart the average in each interval.
 * Cumulative registers (meter usage) chart how much the reading went up in each interval.
 *
 * @typedef {Object} Register
 * @property {string} id - used in config, e.g. 'meter.usage'
 * @property {string} title
 * @property {string} trait - devices must implement this trait to be charted
 * @property {string} [unit] - fixed unit; when absent the unit comes from the device (see unitFrom)
 * @property {'usageUnit'|'producedUnit'} [unitFrom] - MeterReadingSupport property holding the unit
 * @property {import('./useHistoryBuckets.js').HistorySource} source
 */

const meterSource = (field) => ({
  list: listMeterReadingHistory,
  recordsKey: 'meterReadingRecordsList',
  select: (record) => record.meterReading?.[field],
  mode: 'delta',
});
const electricSource = (field) => ({
  list: listElectricDemandHistory,
  recordsKey: 'electricDemandRecordsList',
  select: (record) => selectors[field](record.electricDemand),
  mode: 'mean',
});

// Adding a field to the Meter or Electric trait (and its history) makes it chartable with one entry here.
/** @type {Register[]} */
export const registers = [
  {id: 'meter.usage', title: 'Usage', trait: METER_TRAIT, unitFrom: 'usageUnit', source: meterSource('usage')},
  {id: 'meter.produced', title: 'Produced', trait: METER_TRAIT, unitFrom: 'producedUnit', source: meterSource('produced')},
  {id: 'electric.realPower', title: 'Real power', trait: ELECTRIC_TRAIT, unit: 'kW', source: electricSource('realPower')},
  {id: 'electric.apparentPower', title: 'Apparent power', trait: ELECTRIC_TRAIT, unit: 'kVA', source: electricSource('apparentPower')},
  {id: 'electric.reactivePower', title: 'Reactive power', trait: ELECTRIC_TRAIT, unit: 'kvar', source: electricSource('reactivePower')},
  {id: 'electric.current', title: 'Current', trait: ELECTRIC_TRAIT, unit: 'A', source: electricSource('current')},
  {id: 'electric.voltage', title: 'Voltage', trait: ELECTRIC_TRAIT, unit: 'V', source: electricSource('voltage')},
  {id: 'electric.powerFactor', title: 'Power factor', trait: ELECTRIC_TRAIT, unit: '', source: electricSource('powerFactor')},
];

/**
 * @param {string} id
 * @return {Register|undefined}
 */
export function findRegister(id) {
  return registers.find(r => r.id === id);
}
