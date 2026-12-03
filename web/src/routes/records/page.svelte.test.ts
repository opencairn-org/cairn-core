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

describe('Records page', () => {
	it('shows the empty state for a successful empty answer', async () => {
		renderWith(fakeApi({ '/api/records': () => json({ records: [] }) }));
		expect(await screen.findByText(/No records yet/)).toBeInTheDocument();
	});

	it('shows a backend error as such', async () => {
		renderWith(fakeApi({ '/api/records': () => text('records unavailable', 500) }));
		expect(await screen.findByText(/records unavailable/)).toBeInTheDocument();
		expect(screen.queryByText(/No records yet/)).not.toBeInTheDocument();
	});

	it('shows the outage note while the backend is down', async () => {
		const api = fakeApi({ '/api/records': () => json({ records: [] }) });
		api.mode = 'down';
		renderWith(api);
		expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/Failed to fetch/)).not.toBeInTheDocument();
	});
});
