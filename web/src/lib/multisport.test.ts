import { describe, expect, it } from 'vitest';
import { groupMultisport, type LegRow } from './multisport.js';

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
		expect(entries.map((e) => e.key)).toEqual(['a', 'event:g', 'b']);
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
		expect(entries.map((e) => e.key)).toEqual(['event:g2', 'event:g1']);
	});
});
