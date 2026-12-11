import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import AccountsSync from './AccountsSync.svelte';

vi.mock('$app/navigation', () => ({ refreshAll: vi.fn() }));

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
const accounts = () => json({ accounts: [account] });

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(AccountsSync, { props: { connectionId: 'c1' } });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('AccountsSync', () => {
	it('a failed first load is shown, not an unconnected card', async () => {
		renderWith(fakeApi({ '/api/accounts': () => text('accounts query failed', 500) }));
		expect(await screen.findByText(/accounts query failed/)).toBeInTheDocument();
	});

	it('flags an auth_invalid account as needing reauth', async () => {
		renderWith(
			fakeApi({
				'/api/accounts': () => json({ accounts: [{ ...account, status: 'auth_invalid' }] })
			})
		);
		const badge = await screen.findByText('Needs reauth');
		expect(badge.closest('[title]')?.getAttribute('title')).toMatch(/reconnect/);
	});

	it('an outage gets the neutral note', async () => {
		const api = fakeApi({ '/api/accounts': accounts });
		api.mode = 'down';
		renderWith(api);
		expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
	});

	it('shows "no history" only for a successful empty answer', async () => {
		renderWith(
			fakeApi({ '/api/accounts': accounts, '/api/accounts/a1/history': () => json({ events: [] }) })
		);
		await fireEvent.click(await screen.findByText('🕑 History'));
		expect(await screen.findByText('No import history yet.')).toBeInTheDocument();
	});

	it('a failed history read is not "no history"', async () => {
		renderWith(
			fakeApi({
				'/api/accounts': accounts,
				'/api/accounts/a1/history': () => text('history query failed', 500)
			})
		);
		await fireEvent.click(await screen.findByText('🕑 History'));
		expect(await screen.findByText(/history query failed/)).toBeInTheDocument();
		expect(screen.queryByText('No import history yet.')).not.toBeInTheDocument();
	});

	it('a failed queue read is not "nothing pending"', async () => {
		renderWith(
			fakeApi({
				'/api/accounts': accounts,
				'/api/accounts/a1/queue/items': () => text('queue query failed', 500)
			})
		);
		await fireEvent.click(await screen.findByText('⏳ Queue'));
		expect(await screen.findByText(/queue query failed/)).toBeInTheDocument();
		expect(screen.queryByText(/Nothing pending/)).not.toBeInTheDocument();
	});

	it('a failed auto-import toggle says so and unticks back', async () => {
		renderWith(
			fakeApi({
				'/api/accounts': accounts,
				'PUT /api/accounts/a1/auto-import': () => text('toggle failed', 500)
			})
		);
		await fireEvent.click(await screen.findByText('⚙ Settings'));
		const box = screen.getByLabelText('Auto-import') as HTMLInputElement;
		await fireEvent.click(box);
		expect(await screen.findByText('toggle failed')).toBeInTheDocument();
		expect(box.checked).toBe(true);
	});
});
