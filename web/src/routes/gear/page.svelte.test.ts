import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { backend } from '#lib/backend.svelte.js';
import { fakeApi, json, resetBackend, type FakeApi } from '#lib/testing/fake-api.js';
import type { GearView } from '#lib/gear.js';
import Page from './+page.svelte';
import { load } from './+page.js';

vi.mock('$app/navigation', () => ({ invalidateAll: vi.fn(async () => {}) }));

const bike: GearView = {
	id: 'g1',
	kind: 'bike',
	name: 'Gravel bike',
	brand: '',
	model: '',
	notes: '',
	purchaseDate: '',
	retired: false,
	retiredAt: '',
	totalDistanceM: 1000,
	totalMovingS: 60,
	activityCount: 1,
	refs: []
};

const connectError = (message: string) => json({ code: 'internal', message }, 500);

function renderWith(api: FakeApi, gear: GearView[] = [bike]) {
	vi.stubGlobal('fetch', api.fetch);
	return render(Page, { props: { data: { gear, pending: [], defaults: [] } as never } });
}

afterEach(async () => {
	vi.unstubAllGlobals();
	await resetBackend();
});

describe('Gear page', () => {
	it('shows the empty state for an empty list', () => {
		renderWith(fakeApi({}), []);
		expect(screen.getByText(/No gear yet/)).toBeInTheDocument();
	});

	it('a failed list fails the load (error page), never an empty list', async () => {
		const api = fakeApi({
			'/cairn.v1.GearService/ListGear': () => connectError('gear db down'),
			'/cairn.v1.GearService/ListPendingGearRefs': () => json({}),
			'/cairn.v1.GearService/ListGearDefaults': () => json({})
		});
		const event = {
			fetch: api.fetch,
			url: new URL(location.origin + '/gear'),
			parent: async () => ({ user: { id: 'u1' } })
		};
		await expect(load(event as never)).rejects.toThrow(/gear db down/);
	});

	it('an outage fails the load as an outage', async () => {
		const api = fakeApi({});
		api.mode = 'down';
		const event = {
			fetch: api.fetch,
			url: new URL(location.origin + '/gear'),
			parent: async () => ({ user: { id: 'u1' } })
		};
		await expect(load(event as never)).rejects.toThrow();
		expect(backend.reachable).toBe(false);
	});

	it('a failed action shows the server message', async () => {
		renderWith(
			fakeApi({ '/cairn.v1.GearService/UpdateGear': () => connectError('cannot retire') })
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Retire' }));
		expect(await screen.findByText(/cannot retire/)).toBeInTheDocument();
	});

	it('an action during an outage says it was not done', async () => {
		const api = fakeApi({});
		api.mode = 'down';
		renderWith(api);
		await fireEvent.click(screen.getByRole('button', { name: 'Retire' }));
		expect(await screen.findByText(/Not done: the server is unreachable/)).toBeInTheDocument();
	});

	it('a failed default change snaps the select back', async () => {
		renderWith(
			fakeApi({ '/cairn.v1.GearService/SetGearDefault': () => connectError('default rejected') })
		);
		const select = screen
			.getByText('ride', { selector: 'span' })
			.closest('label')!
			.querySelector('select')!;
		select.value = 'g1';
		await fireEvent.change(select);
		expect(await screen.findByText(/default rejected/)).toBeInTheDocument();
		expect(select.value).toBe('');
	});
});
