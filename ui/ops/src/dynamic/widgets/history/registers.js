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
 * @property {string} group - heading the register is listed under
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
// i indexes ElectricDemand.phasesList: 0 is L1.
const electricPhaseSource = (i, field) => ({
  ...electricSource(field),
  select: (record) => selectors[field](record.electricDemand?.phasesList?.[i]),
});

const phaseFields = [
  {field: 'current', title: 'Current', unit: 'A'},
  {field: 'voltage', title: 'Voltage', unit: 'V'},
  {field: 'realPower', title: 'Real power', unit: 'kW'},
  {field: 'apparentPower', title: 'Apparent power', unit: 'kVA'},
  {field: 'reactivePower', title: 'Reactive power', unit: 'kvar'},
  {field: 'powerFactor', title: 'Power factor', unit: ''},
];
const phaseRegisters = [1, 2, 3].flatMap(n => phaseFields.map(f => ({
  id: `electric.l${n}.${f.field}`,
  title: `${f.title} (L${n})`,
  group: `Phase L${n}`,
  trait: ELECTRIC_TRAIT,
  unit: f.unit,
  source: electricPhaseSource(n - 1, f.field),
})));
// Each phase's lineVoltage is the voltage to the next phase, wrapping round from L3 to L1.
const lineVoltageRegisters = ['L1-L2', 'L2-L3', 'L3-L1'].map((pair, i) => ({
  id: `electric.${pair.toLowerCase().replace('-', '')}.voltage`,
  title: `Line voltage (${pair})`,
  group: 'Line-to-line voltage',
  trait: ELECTRIC_TRAIT,
  unit: 'V',
  source: electricPhaseSource(i, 'lineVoltage'),
}));

// Adding a field to the Meter or Electric trait (and its history) makes it chartable with one entry here.
// Registers in the same group must be next to each other.
/** @type {Register[]} */
export const registers = [
  {id: 'meter.usage', title: 'Usage', group: 'Energy', trait: METER_TRAIT, unitFrom: 'usageUnit', source: meterSource('usage')},
  {id: 'meter.produced', title: 'Produced', group: 'Energy', trait: METER_TRAIT, unitFrom: 'producedUnit', source: meterSource('produced')},
  {id: 'electric.realPower', title: 'Real power', group: 'Totals', trait: ELECTRIC_TRAIT, unit: 'kW', source: electricSource('realPower')},
  {id: 'electric.apparentPower', title: 'Apparent power', group: 'Totals', trait: ELECTRIC_TRAIT, unit: 'kVA', source: electricSource('apparentPower')},
  {id: 'electric.reactivePower', title: 'Reactive power', group: 'Totals', trait: ELECTRIC_TRAIT, unit: 'kvar', source: electricSource('reactivePower')},
  {id: 'electric.current', title: 'Current', group: 'Totals', trait: ELECTRIC_TRAIT, unit: 'A', source: electricSource('current')},
  {id: 'electric.voltage', title: 'Voltage', group: 'Totals', trait: ELECTRIC_TRAIT, unit: 'V', source: electricSource('voltage')},
  {id: 'electric.powerFactor', title: 'Power factor', group: 'Totals', trait: ELECTRIC_TRAIT, unit: '', source: electricSource('powerFactor')},
  {id: 'electric.neutralCurrent', title: 'Neutral current', group: 'Supply', trait: ELECTRIC_TRAIT, unit: 'A', source: electricSource('neutralCurrent')},
  {id: 'electric.frequency', title: 'Frequency', group: 'Supply', trait: ELECTRIC_TRAIT, unit: 'Hz', source: electricSource('frequency')},
  ...phaseRegisters,
  ...lineVoltageRegisters,
];

/**
 * @param {string} id
 * @return {Register|undefined}
 */
export function findRegister(id) {
  return registers.find(r => r.id === id);
}
