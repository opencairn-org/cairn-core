import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text, type FakeApi } from '#lib/testing/fake-api.js';
import TokenManager from './TokenManager.svelte';

const token = {
	id: 't1',
	name: 'laptop CLI',
	prefix: 'cairn_pat_ab',
	status: 'active',
	created_at: '2026-01-01T00:00:00Z',
	expires_at: null,
	last_used_at: null
};

function renderWith(api: FakeApi) {
	vi.stubGlobal('fetch', api.fetch);
	return render(TokenManager);
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('TokenManager', () => {
	it('lists tokens', async () => {
		renderWith(fakeApi({ '/api/pats': () => json({ tokens: [token] }) }));
		expect(await screen.findByText('laptop CLI')).toBeInTheDocument();
	});

	it('an empty answer shows no list and no error', async () => {
		const api = fakeApi({ '/api/pats': () => json({ tokens: [] }) });
		renderWith(api);
		await vi.waitFor(() => expect(api.calls).toContain('GET /api/pats'));
		expect(screen.queryByRole('list')).not.toBeInTheDocument();
		expect(screen.queryByText(/Couldn't load/)).not.toBeInTheDocument();
	});

	it('a backend error shows its message instead of an empty list', async () => {
		renderWith(fakeApi({ '/api/pats': () => text('token store unavailable', 500) }));
		expect(await screen.findByText(/token store unavailable/)).toBeInTheDocument();
	});

	it('an outage gets the neutral note', async () => {
		const api = fakeApi({ '/api/pats': () => json({ tokens: [token] }) });
		api.mode = 'down';
		renderWith(api);
		expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText('laptop CLI')).not.toBeInTheDocument();
	});

	it('a failed revoke says so', async () => {
		renderWith(
			fakeApi({
				'/api/pats': () => json({ tokens: [token] }),
				'DELETE /api/pats/t1': () => text('revoke failed: db locked', 500)
			})
		);
		await fireEvent.click(await screen.findByRole('button', { name: 'Revoke' }));
		expect(await screen.findByText(/revoke failed: db locked/)).toBeInTheDocument();
	});

	it('a revoke during an outage says it was not done', async () => {
		const api = fakeApi({ '/api/pats': () => json({ tokens: [token] }) });
		renderWith(api);
		const revoke = await screen.findByRole('button', { name: 'Revoke' });
		api.mode = 'down';
		await fireEvent.click(revoke);
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
	});
});
