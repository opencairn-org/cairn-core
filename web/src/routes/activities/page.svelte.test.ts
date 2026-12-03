import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/activities') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), refreshAll: vi.fn() }));

const feed = (activities: object[]) => ({
	total: activities.length,
	matched: activities.length,
	facets: { types: [], disciplines: [] },
	activities,
	has_more: false
});
const ride = {
	id: 'a1',
	title: 'Morning Ride',
	type: 'ride',
	discipline: '',
	start_time: '2026-11-30T07:00:00Z',
	timezone: 'Europe/Berlin',
	elapsed_duration_s: 3600,
	distance_m: 30000,
	elevation_gain_m: 200,
	tss: null,
	start_place: '',
	gear_unset: false
};
// The filter bar's gear chips; empty is fine for these tests.
const gear = { '/cairn.v1.GearService/ListGear': () => json({ gear: [] }) };

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, { props: { data: {} } as never });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Activities page', () => {
	it('lists the activities', async () => {
		renderWith(fakeApi({ ...gear, '/api/activities/feed': () => json(feed([ride])) }));
		expect(await screen.findByText('Morning Ride')).toBeInTheDocument();
	});

	it('shows the empty state only for a successful empty answer', async () => {
		renderWith(fakeApi({ ...gear, '/api/activities/feed': () => json(feed([])) }));
		expect(await screen.findByText(/No activities yet/)).toBeInTheDocument();
	});

	it('a backend error is shown, not "no activities"', async () => {
		renderWith(fakeApi({ ...gear, '/api/activities/feed': () => text('feed query failed', 500) }));
		expect(await screen.findByText(/feed query failed/)).toBeInTheDocument();
		expect(screen.queryByText(/No activities yet/)).not.toBeInTheDocument();
	});

	for (const mode of ['down', 'gateway'] as const) {
		it(`an outage (${mode}) gets the neutral note, not "no activities"`, async () => {
			const api = fakeApi({ ...gear, '/api/activities/feed': () => json(feed([ride])) });
			api.mode = mode;
			renderWith(api);
			expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
			expect(screen.queryByText(/No activities yet/)).not.toBeInTheDocument();
		});
	}

	it('a failed upload during an outage says it was not done', async () => {
		const api = fakeApi({ ...gear, '/api/activities/feed': () => json(feed([ride])) });
		const { container } = renderWith(api);
		await screen.findByText('Morning Ride');
		api.mode = 'down';
		const input = container.querySelector('input[type=file]') as HTMLInputElement;
		const file = new File(['<gpx/>'], 'ride.gpx', { type: 'application/gpx+xml' });
		await fireEvent.change(input, { target: { files: [file] } });
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
	});
});
