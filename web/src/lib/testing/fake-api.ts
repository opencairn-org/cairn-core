// Test helper: a fake same-origin API behind the real backend watch, with an
// off switch. `api.fetch` is what the page's global fetch should be; the shared
// `backend` status probes the fake, so outages register as in the app.
import { backend, watchBackend } from '#lib/backend.svelte.js';

type Handler = (req: { url: URL; init: RequestInit | undefined }) => Response | Promise<Response>;

export interface FakeApi {
	fetch: typeof fetch;
	// 'down': nothing listening (fetch rejects); 'gateway': proxy answers 502.
	mode: 'up' | 'down' | 'gateway';
	calls: string[];
}

export function fakeApi(routes: Record<string, Handler>, origin = location.origin): FakeApi {
	const api: FakeApi = { fetch: globalThis.fetch, mode: 'up', calls: [] };
	const base = (async (input: RequestInfo | URL, init?: RequestInit) => {
		const url = new URL(input instanceof Request ? input.url : String(input), origin);
		api.calls.push(`${init?.method ?? 'GET'} ${url.pathname}`);
		if (api.mode === 'down') throw new TypeError('Failed to fetch');
		if (api.mode === 'gateway') return new Response('Bad Gateway', { status: 502 });
		if (url.pathname === '/api/version') return Response.json({ version: 'test' });
		const handler = routes[url.pathname] ?? routes[`${init?.method ?? 'GET'} ${url.pathname}`];
		if (!handler) return new Response('not found', { status: 404 });
		return handler({ url, init });
	}) as typeof fetch;
	backend.useProbe(async () => {
		const res = await base('/api/version');
		return res.ok;
	});
	api.fetch = watchBackend(base, origin, backend);
	return api;
}

// Puts the shared status back to 'up' between tests.
export async function resetBackend() {
	backend.useProbe(async () => true);
	await backend.check();
	backend.settle(false);
}

export const json = (body: unknown, status = 200) => Response.json(body, { status });
export const text = (body: string, status: number) => new Response(body, { status });
