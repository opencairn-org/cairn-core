import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	const r = render(Page);
	return { ...r, submit: () => fireEvent.submit(r.container.querySelector('form')!) };
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Forgot-password page', () => {
	it("shows the server's generic answer", async () => {
		const { submit } = renderWith(
			fakeApi({ '/auth/password/forgot': () => json({ ok: true, message: 'Check your inbox.' }) })
		);
		await submit();
		expect(await screen.findByText('Check your inbox.')).toBeInTheDocument();
	});

	it('an outage does not claim a link is on its way', async () => {
		const api = fakeApi({ '/auth/password/forgot': () => json({ ok: true }) });
		api.mode = 'down';
		const { submit } = renderWith(api);
		await submit();
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/reset link is on its way/)).not.toBeInTheDocument();
	});
});
