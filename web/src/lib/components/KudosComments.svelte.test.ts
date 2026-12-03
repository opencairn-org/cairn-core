import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { fakeApi, json, resetBackend, text, type FakeApi } from '#lib/testing/fake-api.js';
import KudosComments from './KudosComments.svelte';

const kudos = { count: 2, has_kudos: false, kudosers: [] };
const comment = {
	id: 'c1',
	body: 'Nice ride!',
	created_at: '2026-11-30T08:00:00Z',
	author: { id: 'u2', username: 'bob', display_name: 'Bob', avatar_url: '' }
};
const routes = (comments: object[]) => ({
	'GET /api/activities/a1/kudos': () => json(kudos),
	'GET /api/activities/a1/comments': () => json({ comments })
});

function renderWith(api: FakeApi) {
	vi.stubGlobal('fetch', api.fetch);
	return render(KudosComments, { props: { activityId: 'a1' } });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('KudosComments', () => {
	it('shows kudos and comments', async () => {
		renderWith(fakeApi(routes([comment])));
		expect(await screen.findByText('Nice ride!')).toBeInTheDocument();
		expect(screen.getByText('2 kudos')).toBeInTheDocument();
	});

	it('shows "no comments" only for a successful empty answer', async () => {
		renderWith(fakeApi(routes([])));
		expect(await screen.findByText('No comments yet.')).toBeInTheDocument();
	});

	it('a backend error is shown, not "no comments" / "0 kudos"', async () => {
		renderWith(
			fakeApi({
				'GET /api/activities/a1/kudos': () => text('kudos query failed', 500),
				'GET /api/activities/a1/comments': () => text('comments query failed', 500)
			})
		);
		expect(await screen.findByText(/comments query failed/)).toBeInTheDocument();
		expect(screen.getByText(/kudos query failed/)).toBeInTheDocument();
		expect(screen.queryByText('No comments yet.')).not.toBeInTheDocument();
		expect(screen.queryByText('0 kudos')).not.toBeInTheDocument();
	});

	it('an outage gets the neutral note, not "no comments"', async () => {
		const api = fakeApi(routes([comment]));
		api.mode = 'down';
		renderWith(api);
		// Both the kudos count and the comment list.
		await waitFor(() =>
			expect(screen.getAllByText(/while the server is unreachable/)).toHaveLength(2)
		);
		expect(screen.queryByText('No comments yet.')).not.toBeInTheDocument();
		expect(screen.queryByText('0 kudos')).not.toBeInTheDocument();
	});

	it('a kudos that was not saved says so', async () => {
		renderWith(
			fakeApi({
				...routes([]),
				'POST /api/activities/a1/kudos': () => text('kudos are closed', 500)
			})
		);
		await screen.findByText('No comments yet.');
		await fireEvent.click(screen.getByRole('button', { name: /Kudos/ }));
		expect(await screen.findByText('kudos are closed')).toBeInTheDocument();
		expect(screen.getByText('2 kudos')).toBeInTheDocument();
	});

	it('a comment that was not posted says so and keeps the draft', async () => {
		const api = fakeApi(routes([]));
		renderWith(api);
		await screen.findByText('No comments yet.');
		api.mode = 'down';
		const input = screen.getByPlaceholderText('Add a comment…');
		await fireEvent.input(input, { target: { value: 'Great pace' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Post' }));
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
		expect(input).toHaveValue('Great pace');
	});
});
