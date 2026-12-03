import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, { props: { data: {} } as never });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Following feed page', () => {
	it('says "nothing here" only for a successful empty answer', async () => {
		renderWith(fakeApi({ '/api/feed/following': () => json({ activities: [], has_more: false }) }));
		expect(await screen.findByText(/Nothing here yet/)).toBeInTheDocument();
	});

	it('a backend error shows its message, not "nothing here"', async () => {
		renderWith(fakeApi({ '/api/feed/following': () => text('feed query failed', 500) }));
		expect(await screen.findByText(/feed query failed/)).toBeInTheDocument();
		expect(screen.queryByText(/Nothing here yet/)).not.toBeInTheDocument();
	});

	it('an outage gets the neutral note, not "nothing here"', async () => {
		const api = fakeApi({ '/api/feed/following': () => json({ activities: [] }) });
		api.mode = 'down';
		renderWith(api);
		expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/Nothing here yet/)).not.toBeInTheDocument();
	});
});
