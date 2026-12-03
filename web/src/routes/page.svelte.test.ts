import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

const week = (count: number) => ({
	count,
	distance_m: 10000 * count,
	moving_s: 3600 * count,
	elevation_gain_m: 100 * count
});
const overview = (count: number) => ({
	totals: week(count),
	by_sport: [],
	recent: [],
	this_week: week(count),
	last_week: week(count)
});

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, {
		props: { data: { user: { displayName: 'Ada' }, features: { federation: false } } } as never
	});
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Overview page', () => {
	it('shows the empty states only for a successful empty answer', async () => {
		renderWith(
			fakeApi({
				'/api/overview': () => json(overview(0)),
				'/api/feed/home': () => json({ activities: [] })
			})
		);
		expect(await screen.findByText(/Nothing in your feed yet/)).toBeInTheDocument();
		expect(await screen.findAllByText('No activities.')).toHaveLength(2);
	});

	it('a backend error is shown, not "no activities" / "nothing in your feed"', async () => {
		renderWith(
			fakeApi({
				'/api/overview': () => text('overview query failed', 500),
				'/api/feed/home': () => text('feed query failed', 500)
			})
		);
		expect(await screen.findByText(/feed query failed/)).toBeInTheDocument();
		expect(screen.getAllByText(/overview query failed/)).toHaveLength(2);
		expect(screen.queryByText('No activities.')).not.toBeInTheDocument();
		expect(screen.queryByText(/Nothing in your feed yet/)).not.toBeInTheDocument();
	});

	it('an outage gets the neutral note, not empty states', async () => {
		const api = fakeApi({
			'/api/overview': () => json(overview(2)),
			'/api/feed/home': () => json({ activities: [] })
		});
		api.mode = 'down';
		renderWith(api);
		// Two week blocks + the feed.
		await waitFor(() =>
			expect(screen.getAllByText(/while the server is unreachable/)).toHaveLength(3)
		);
		expect(screen.queryByText('No activities.')).not.toBeInTheDocument();
		expect(screen.queryByText(/Nothing in your feed yet/)).not.toBeInTheDocument();
	});
});
