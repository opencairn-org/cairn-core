import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

const stats = (count: number) => ({
	totals: { count, distance_m: 42000, moving_s: 9000, elevation_gain_m: 300 },
	by_sport: [],
	by_discipline: [],
	by_year: [],
	records: { longest_distance: null, longest_duration: null }
});

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	// The page reads nothing from data beyond the guard.
	return render(Page, { props: { data: {} } as never });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Stats page', () => {
	it('shows the totals', async () => {
		renderWith(fakeApi({ '/api/stats': () => json(stats(3)) }));
		expect(await screen.findByText('42.00 km')).toBeInTheDocument();
	});

	it('shows the empty state only for a successful empty answer', async () => {
		renderWith(fakeApi({ '/api/stats': () => json(stats(0)) }));
		expect(await screen.findByText(/No activities yet/)).toBeInTheDocument();
	});

	it('a backend error is a page error, not "no activities"', async () => {
		renderWith(fakeApi({ '/api/stats': () => text('stats query failed', 500) }));
		expect(await screen.findByText(/stats query failed/)).toBeInTheDocument();
		expect(screen.queryByText(/No activities yet/)).not.toBeInTheDocument();
	});

	for (const mode of ['down', 'gateway'] as const) {
		it(`an outage (${mode}) gets the neutral note, not "no activities"`, async () => {
			const api = fakeApi({ '/api/stats': () => json(stats(3)) });
			api.mode = mode;
			renderWith(api);
			expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
			expect(screen.queryByText(/No activities yet/)).not.toBeInTheDocument();
		});
	}
});
