// Grouping the legs of a multisport event in a list of activities.

/** What the grouping needs to know about a list row. */
export type LegRow = {
	id: string;
	elapsed_duration_s: number;
	distance_m: number | null;
	multisport_leg?: number;
	multisport_group?: string;
};

/** A row of the list: one activity, or the legs of one multisport event together. */
export type ListEntry<T extends LegRow> =
	| { kind: 'single'; key: string; activity: T }
	| {
			kind: 'event';
			key: string;
			legs: T[];
			// Null when no leg shown has a distance (pool swims, indoor legs).
			distance_m: number | null;
			elapsed_duration_s: number;
	  };

/** The sum of the values that are there; null when none is. */
export function sumKnown(values: (number | null | undefined)[]): number | null {
	const known = values.filter((v): v is number => v != null);
	return known.length ? known.reduce((sum, v) => sum + v, 0) : null;
}

/**
 * Puts the legs of a multisport event that follow each other in `rows` into
 * one entry, in the order they were done. A leg that stands alone (the others
 * filtered out, or on another page) stays a row of its own.
 *
 * The list leaves the transitions out, so the totals are those of the legs
 * shown, not of the whole event.
 *
 * Meant for a list in order of time: under another order the legs of one
 * event may come apart, and each run of them becomes an entry of its own.
 */
export function groupMultisport<T extends LegRow>(rows: T[]): ListEntry<T>[] {
	const entries: ListEntry<T>[] = [];
	let run: T[] = [];
	const close = () => {
		if (run.length > 1) {
			const legs = [...run].sort((a, b) => (a.multisport_leg ?? 0) - (b.multisport_leg ?? 0));
			entries.push({
				kind: 'event',
				// One event can form several runs; the first leg tells them apart.
				key: `event:${legs[0]?.multisport_group}:${legs[0]?.id}`,
				legs,
				distance_m: sumKnown(legs.map((leg) => leg.distance_m)),
				elapsed_duration_s: legs.reduce((sum, leg) => sum + leg.elapsed_duration_s, 0)
			});
		} else {
			for (const activity of run) entries.push({ kind: 'single', key: activity.id, activity });
		}
		run = [];
	};
	for (const row of rows) {
		const group = row.multisport_group;
		if (!group || group !== run[run.length - 1]?.multisport_group) close();
		if (group) run.push(row);
		else entries.push({ kind: 'single', key: row.id, activity: row });
	}
	close();
	return entries;
}
