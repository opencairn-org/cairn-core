import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { goto } from '$app/navigation';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/signup?code=INV1') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), refreshAll: vi.fn() }));

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	const r = render(Page, { props: { data: {} as never } });
	return { ...r, submit: () => fireEvent.submit(r.container.querySelector('form')!) };
}

afterEach(async () => {
	vi.unstubAllGlobals();
	vi.mocked(goto).mockClear();
	await resetBackend();
});

describe('Signup page', () => {
	it('signs up and goes home', async () => {
		const { submit } = renderWith(fakeApi({ '/auth/invite/redeem': () => json({ ok: true }) }));
		await submit();
		await vi.waitFor(() => expect(goto).toHaveBeenCalledWith('/'));
	});

	it("shows the server's reason for a rejection", async () => {
		const { submit } = renderWith(
			fakeApi({ '/auth/invite/redeem': () => text('invite code is invalid', 400) })
		);
		await submit();
		expect(await screen.findByText('invite code is invalid')).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
	});

	for (const mode of ['down', 'gateway'] as const) {
		it(`an outage (${mode}) says the account was not created`, async () => {
			const api = fakeApi({ '/auth/invite/redeem': () => json({ ok: true }) });
			api.mode = mode;
			const { submit } = renderWith(api);
			await submit();
			expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
			expect(goto).not.toHaveBeenCalled();
		});
	}
});
