import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { invalidateAll } from '$app/navigation';
import { backend } from '#lib/backend.svelte.js';
import { resetBackend } from '#lib/testing/fake-api.js';
import BackendBanner from './BackendBanner.svelte';

vi.mock('$app/navigation', () => ({ invalidateAll: vi.fn(async () => {}) }));

let up = false;
beforeEach(() => {
	up = false;
	backend.useProbe(async () => up);
	vi.mocked(invalidateAll).mockClear();
});
afterEach(resetBackend);

describe('BackendBanner', () => {
	it('is hidden while the backend is up', () => {
		render(BackendBanner);
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('shows the outage with a retry countdown', async () => {
		render(BackendBanner);
		await backend.check();
		expect(await screen.findByRole('alert')).toHaveTextContent("Can't reach the Cairn server");
		expect(screen.getByRole('alert')).toHaveTextContent(/Retrying in \ds/);
	});

	it('Retry now: still down keeps the banner, back up reloads page data', async () => {
		render(BackendBanner);
		await backend.check();
		const retry = await screen.findByRole('button', { name: 'Retry now' });

		await fireEvent.click(retry);
		await vi.waitFor(() => expect(retry).not.toBeDisabled());
		expect(screen.getByRole('alert')).toBeInTheDocument();
		expect(invalidateAll).not.toHaveBeenCalled();

		up = true;
		const generation = backend.generation;
		await fireEvent.click(retry);
		await vi.waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
		expect(invalidateAll).toHaveBeenCalledOnce();
		expect(backend.generation).toBe(generation + 1);
		expect(backend.state).toBe('up');
	});

	it('an automatic recovery offers a reload, or a dismiss', async () => {
		render(BackendBanner);
		await backend.check();
		up = true;
		await backend.check(); // what the retry timer does
		expect(await screen.findByRole('status')).toHaveTextContent('reachable again');

		await fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
		await vi.waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
		expect(invalidateAll).not.toHaveBeenCalled();

		up = false;
		await backend.check();
		up = true;
		await backend.check();
		await fireEvent.click(await screen.findByRole('button', { name: 'Reload data' }));
		await vi.waitFor(() => expect(invalidateAll).toHaveBeenCalledOnce());
		expect(backend.state).toBe('up');
	});
});
