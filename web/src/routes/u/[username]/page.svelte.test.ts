import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text } from '#lib/testing/fake-api.js';
import Page from './+page.svelte';

const profile = {
	user: { id: 'u2', username: 'bob', display_name: 'Bob', avatar_url: '' },
	is_public: true,
	is_self: false,
	is_following: false,
	followers_count: 4,
	following_count: 1,
	activities: []
};

function renderWith(api: { fetch: typeof fetch }) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, { props: { data: { username: 'bob', user: { id: 'u1' } } } as never });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Athlete profile page', () => {
	it('says "not found" only when the server said so', async () => {
		renderWith(fakeApi({}));
		expect(await screen.findByText('Athlete not found.')).toBeInTheDocument();
	});

	it('a backend error shows its message, not "not found"', async () => {
		renderWith(fakeApi({ '/api/profiles/bob': () => text('profile query failed', 500) }));
		expect(await screen.findByText(/profile query failed/)).toBeInTheDocument();
		expect(screen.queryByText('Athlete not found.')).not.toBeInTheDocument();
	});

	it('an outage gets the neutral note, not "not found"', async () => {
		const api = fakeApi({ '/api/profiles/bob': () => json(profile) });
		api.mode = 'down';
		renderWith(api);
		expect(await screen.findByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText('Athlete not found.')).not.toBeInTheDocument();
	});

	it('a failed follow says so and leaves the state alone', async () => {
		renderWith(
			fakeApi({
				'/api/profiles/bob': () => json(profile),
				'POST /api/users/u2/follow': () => text('follow refused', 500)
			})
		);
		await fireEvent.click(await screen.findByRole('button', { name: 'Follow' }));
		expect(await screen.findByText('follow refused')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Follow' })).toBeInTheDocument();
		expect(screen.getByText('4')).toBeInTheDocument();
	});
});
