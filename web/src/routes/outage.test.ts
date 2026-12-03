// Backend outages against the real route loads (#267): the root layout must
// not read an outage as "logged out", and Login must not read it as "no
// sign-in methods". Each load runs through the watched fetch, as in the app.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type LoadFailure, RETRY_MIN_MS, backend, watchBackend } from '#lib/backend.svelte.js';
import { load as layoutLoad } from './+layout';
import { load as loginLoad } from './login/+page';

const ORIGIN = 'http://cairn.test';

type Mode = 'up' | 'refused' | 'bad-gateway' | 'internal';

// A fake backend behind a fake proxy. 'refused' = nothing listening;
// 'bad-gateway' = proxy up, backend down; 'internal' = backend up but failing.
interface FakeServer {
	mode: Mode;
	fetch: typeof fetch;
}

function fakeServer(rpc: Record<string, unknown>): FakeServer {
	const server: FakeServer = { mode: 'up', fetch: globalThis.fetch };
	server.fetch = (async (input: RequestInfo | URL) => {
		const path = new URL(String(input), ORIGIN).pathname;
		if (server.mode === 'refused') throw new TypeError('Failed to fetch');
		if (server.mode === 'bad-gateway') return new Response('Bad Gateway', { status: 502 });
		if (path === '/api/version') return Response.json({ version: 'test' });
		if (server.mode === 'internal') {
			return Response.json({ code: 'internal', message: 'db is down' }, { status: 500 });
		}
		if (path === '/api/instance/features') return Response.json({ federation: true });
		const method = path.split('/').pop()!;
		if (method in rpc) return Response.json(rpc[method]);
		return Response.json({ code: 'unimplemented', message: method }, { status: 501 });
	}) as typeof fetch;
	return server;
}

const signedIn = {
	GetCurrentUser: { user: { id: 'u1', username: 'ada', displayName: 'Ada' }, permissions: [] },
	ListNotifications: { notifications: [] },
	GetLoginMethods: { passwordEnabled: true }
};

function watched(server: { fetch: typeof fetch }) {
	backend.useProbe(async () => {
		const res = await server.fetch('/api/version');
		return res.ok;
	});
	return watchBackend(server.fetch, ORIGIN, backend);
}

// Load events are large; the loads under test use only these fields.
type LayoutEvent = Parameters<typeof layoutLoad>[0];
type LoginEvent = Parameters<typeof loginLoad>[0];
type LoginData = { passwordEnabled: boolean; oidcClients: unknown[]; failure: LoadFailure | null };

async function runLayout(fetch: typeof globalThis.fetch): Promise<Record<string, unknown>> {
	const data = await layoutLoad({ fetch, url: new URL(`${ORIGIN}/stats`) } as LayoutEvent);
	return data as Record<string, unknown>;
}

async function runLogin(fetch: typeof globalThis.fetch): Promise<LoginData> {
	const event = { fetch, url: new URL(`${ORIGIN}/login`), parent: async () => ({ user: null }) };
	return (await loginLoad(event as unknown as LoginEvent)) as LoginData;
}

beforeEach(() => vi.useFakeTimers());
afterEach(async () => {
	// Leave the shared status up for the next test.
	backend.useProbe(async () => true);
	await backend.check();
	backend.settle(false);
	vi.useRealTimers();
});

describe('root layout load', () => {
	it('loads the signed-in user when the backend is up', async () => {
		const server = fakeServer(signedIn);
		const data = await runLayout(watched(server));
		expect(data).toMatchObject({ user: { username: 'ada' }, features: { federation: true } });
	});

	for (const mode of ['refused', 'bad-gateway'] as const) {
		it(`waits out an outage on initial load (${mode}) instead of going "logged out"`, async () => {
			const server = fakeServer(signedIn);
			server.mode = mode;
			let data: Record<string, unknown> | undefined;
			void runLayout(watched(server)).then((d) => (data = d));

			await vi.advanceTimersByTimeAsync(RETRY_MIN_MS * 7);
			expect(data).toBeUndefined();
			expect(backend.state).toBe('down');

			server.mode = 'up';
			await vi.advanceTimersByTimeAsync(RETRY_MIN_MS * 16);
			expect(data).toMatchObject({ user: { username: 'ada' }, features: { federation: true } });
			// The page renders fresh, so no "reload data" prompt.
			expect(backend.state).toBe('up');
		});
	}

	it('renders the shell logged out when the backend answers with an error', async () => {
		const server = fakeServer(signedIn);
		server.mode = 'internal';
		vi.spyOn(console, 'warn').mockImplementation(() => {});
		const data = await runLayout(watched(server));
		expect(data).toMatchObject({ user: null });
		expect(backend.state).toBe('up');
	});

	it('treats a missing session as logged out', async () => {
		const server = fakeServer({});
		const base = server.fetch;
		server.fetch = (async (input: RequestInfo | URL, init?: RequestInit) =>
			String(input).endsWith('/GetCurrentUser')
				? Response.json({ code: 'unauthenticated', message: 'no session' }, { status: 401 })
				: base(input, init)) as typeof fetch;
		const data = await runLayout(watched(server));
		expect(data).toMatchObject({ user: null, features: { federation: true } });
	});
});

describe('login load', () => {
	it('returns the configured methods with no failure', async () => {
		const server = fakeServer(signedIn);
		expect(await runLogin(watched(server))).toMatchObject({
			passwordEnabled: true,
			failure: null
		});
	});

	it('genuinely empty: no methods, no failure', async () => {
		const server = fakeServer({ GetLoginMethods: {} });
		expect(await runLogin(watched(server))).toMatchObject({
			passwordEnabled: false,
			oidcClients: [],
			failure: null
		});
	});

	it('an outage is a failure flagged as such, not "no methods configured"', async () => {
		const server = fakeServer(signedIn);
		server.mode = 'bad-gateway';
		vi.spyOn(console, 'warn').mockImplementation(() => {});
		const data = await runLogin(watched(server));
		expect(data.failure).toMatchObject({ outage: true });
	});

	it('a backend error while reachable is a page-specific failure', async () => {
		const server = fakeServer(signedIn);
		server.mode = 'internal';
		vi.spyOn(console, 'warn').mockImplementation(() => {});
		const data = await runLogin(watched(server));
		expect(data.failure).toMatchObject({ outage: false });
		expect(data.failure?.message).toContain('db is down');
	});

	it('recovers after a retry: the rerun load finds the methods', async () => {
		const server = fakeServer(signedIn);
		server.mode = 'refused';
		vi.spyOn(console, 'warn').mockImplementation(() => {});
		const fetch = watched(server);
		expect((await runLogin(fetch)).failure).toMatchObject({ outage: true });

		server.mode = 'up';
		expect(await backend.check()).toBe(true);
		expect(backend.state).toBe('restored');
		// What the banner's "Reload data" does: rerun loads, remount pages.
		const again = await runLogin(fetch);
		backend.settle(true);
		expect(again).toMatchObject({ passwordEnabled: true, failure: null });
		expect(backend.state).toBe('up');
	});
});
