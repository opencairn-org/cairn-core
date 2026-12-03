import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/connections') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), refreshAll: vi.fn() }));

const strava = { provider: 'strava', display_name: 'Strava', oauth: true };
const conn = {
	id: 'c1',
	provider: 'strava',
	display_name: 'Strava',
	label: 'Road bike',
	client_id: '12345',
	has_secret: true,
	oauth: true
};
const account = {
	id: 'a1',
	provider: 'strava',
	connection_id: 'c1',
	provider_account_id: '777',
	label: '',
	status: 'active',
	imported: 3,
	provider_total: 0,
	last_sync_at: null,
	watermark: null,
	rate_limited: false,
	rate_limit_budget: null,
	discovering: false,
	poll_interval_seconds: 0,
	auto_import_enabled: true,
	assigned_worker: '',
	worker_pools: [],
	queue: { pending: 0, in_progress: 0, done: 0, failed: 0, skipped: 0 }
};

const routes = (connections: object[], accounts: object[] = []) => ({
	'/api/connections': () => json({ connections, providers: [strava] }),
	'/api/accounts': () => json({ accounts }),
	'/api/webhook-endpoints': () => json({ endpoints: [] })
});

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, { props: { data: { user: {}, isAdmin: false } as never } });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Connections page', () => {
	it('shows "no connections" only for a successful empty answer', async () => {
		renderWith(fakeApi(routes([])));
		expect(await screen.findByText(/No connections yet/)).toBeInTheDocument();
	});

	it('marks a connected account', async () => {
		renderWith(fakeApi(routes([conn], [account])));
		expect(await screen.findByText('● connected')).toBeInTheDocument();
		expect(screen.getByText('Reconnect')).toBeInTheDocument();
	});

	it('a backend error is a page error, not "no connections"', async () => {
		renderWith(
			fakeApi({ ...routes([]), '/api/connections': () => text('connections query failed', 500) })
		);
		expect(await screen.findByText(/connections query failed/)).toBeInTheDocument();
		expect(screen.queryByText(/No connections yet/)).not.toBeInTheDocument();
	});

	it('failing to read accounts is not "not connected"', async () => {
		renderWith(
			fakeApi({ ...routes([conn]), '/api/accounts': () => text('accounts query failed', 500) })
		);
		expect((await screen.findAllByText(/accounts query failed/)).length).toBeGreaterThan(0);
	});

	for (const mode of ['down', 'gateway'] as const) {
		it(`an outage (${mode}) gets the neutral note, not "no connections"`, async () => {
			const api = fakeApi(routes([]));
			api.mode = mode;
			renderWith(api);
			expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
			expect(screen.queryByText(/No connections yet/)).not.toBeInTheDocument();
		});
	}

	it('a failed delete says so', async () => {
		vi.stubGlobal('confirm', () => true);
		const api = fakeApi({
			...routes([conn]),
			'DELETE /api/connections/c1': () => text('connection is in use', 409)
		});
		renderWith(api);
		await fireEvent.click(await screen.findByText('Delete'));
		expect(await screen.findByText('connection is in use')).toBeInTheDocument();
	});

	it('a delete during an outage says it did not happen', async () => {
		vi.stubGlobal('confirm', () => true);
		const api = fakeApi(routes([conn]));
		renderWith(api);
		const del = await screen.findByText('Delete');
		api.mode = 'down';
		await fireEvent.click(del);
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
	});
});
