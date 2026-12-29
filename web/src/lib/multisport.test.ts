import { describe, expect, it } from 'vitest';
import { groupMultisport, sumKnown, type LegRow } from './multisport.js';

const row = (id: string, group?: string, leg?: number, distance: number | null = 1000): LegRow => ({
	id,
	elapsed_duration_s: 600,
	distance_m: distance,
	...(group ? { multisport_group: group } : {}),
	...(leg ? { multisport_leg: leg } : {})
});

describe('groupMultisport', () => {
	it('puts legs that follow each other into one entry, in the order they were done', () => {
		// Newest first, as the list comes: the run was the last leg.
		const entries = groupMultisport([
			row('a'),
			row('run', 'g', 5),
			row('ride', 'g', 3, null),
			row('swim', 'g', 1),
			row('b')
		]);
		expect(entries.map((e) => e.key)).toEqual(['a', 'event:g:swim', 'b']);
		const event = entries[1];
		if (event?.kind !== 'event') throw new Error('expected an event');
		expect(event.legs.map((l) => l.id)).toEqual(['swim', 'ride', 'run']);
		expect(event.distance_m).toBe(2000);
		expect(event.elapsed_duration_s).toBe(1800);
	});

	it('leaves a leg on its own as a row', () => {
		// A filter for runs leaves one leg of each event.
		const entries = groupMultisport([row('run1', 'g1', 5), row('run2', 'g2', 5), row('c')]);
		expect(entries.map((e) => e.key)).toEqual(['run1', 'run2', 'c']);
		expect(entries.every((e) => e.kind === 'single')).toBe(true);
	});

	it('keeps two events apart that follow each other', () => {
		const entries = groupMultisport([
			row('b2', 'g2', 3),
			row('b1', 'g2', 1),
			row('a2', 'g1', 3),
			row('a1', 'g1', 1)
		]);
		expect(entries.map((e) => e.key)).toEqual(['event:g2:b1', 'event:g1:a1']);
	});

	it('gives each run of one event its own key when another row comes between', () => {
		const entries = groupMultisport([
			row('run2', 'g', 4),
			row('run1', 'g', 3),
			row('other'),
			row('swim2', 'g', 2),
			row('swim1', 'g', 1)
		]);
		const keys = entries.map((e) => e.key);
		expect(keys).toEqual(['event:g:run1', 'other', 'event:g:swim1']);
		expect(new Set(keys).size).toBe(keys.length);
	});

	it('has no distance when no leg has one', () => {
		const entries = groupMultisport([row('b', 'g', 2, null), row('a', 'g', 1, null)]);
		const event = entries[0];
		if (event?.kind !== 'event') throw new Error('expected an event');
		expect(event.distance_m).toBeNull();
	});
});

describe('sumKnown', () => {
	it('adds what is there and is null when nothing is', () => {
		expect(sumKnown([1, null, 2, undefined])).toBe(3);
		expect(sumKnown([null, undefined])).toBeNull();
		expect(sumKnown([])).toBeNull();
	});
});
