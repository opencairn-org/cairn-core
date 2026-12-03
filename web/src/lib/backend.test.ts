import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	BackendStatus,
	PROBE_URL,
	RETRY_MAX_MS,
	RETRY_MIN_MS,
	backend,
	failureText,
	installBackendWatch,
	loadFailure,
	probeBackend,
	watchBackend,
	whileReachable
} from './backend.svelte';
import { m } from '#lib/paraglide/messages.js';

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

const ORIGIN = 'http://cairn.test';

// A probe whose answer the test flips; counts calls.
function fakeProbe(initial: boolean) {
	const p = { up: initial, calls: 0, probe: async () => (p.calls++, p.up) };
	return p;
}

describe('BackendStatus', () => {
	it('starts up and stays up on a good probe', async () => {
		const p = fakeProbe(true);
		const s = new BackendStatus(p.probe);
		expect(s.reachable).toBe(true);
		expect(await s.check()).toBe(true);
		expect(s.state).toBe('up');
		expect(s.nextRetryAt).toBe(0);
	});

	it('goes down on a failed probe and counts a throwing probe as failed', async () => {
		const s = new BackendStatus(async () => {
			throw new TypeError('Failed to fetch');
		});
		expect(await s.check()).toBe(false);
		expect(s.state).toBe('down');
		expect(s.reachable).toBe(false);
	});

	it('shares one probe between concurrent checks', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await Promise.all([s.check(), s.check(), s.check()]);
		expect(p.calls).toBe(1);
	});

	it('retries with back-off while down, capped', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await s.check();
		expect(s.nextRetryAt).toBe(Date.now() + RETRY_MIN_MS);
		const delays: number[] = [];
		for (let i = 0; i < 6; i++) {
			const before = p.calls;
			const wait = s.nextRetryAt - Date.now();
			await vi.advanceTimersByTimeAsync(wait - 1);
			expect(p.calls).toBe(before);
			await vi.advanceTimersByTimeAsync(1);
			expect(p.calls).toBe(before + 1);
			delays.push(wait);
		}
		expect(delays).toEqual([2000, 4000, 8000, 16000, RETRY_MAX_MS, RETRY_MAX_MS]);
	});

	it('turns restored when the backend comes back with nobody waiting', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await s.check();
		p.up = true;
		await vi.advanceTimersByTimeAsync(RETRY_MIN_MS);
		expect(s.state).toBe('restored');
		expect(s.reachable).toBe(true);
		expect(s.nextRetryAt).toBe(0);
		// No further probing once back.
		const calls = p.calls;
		await vi.advanceTimersByTimeAsync(RETRY_MAX_MS * 2);
		expect(p.calls).toBe(calls);
	});

	it('resets the back-off after a recovery', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await s.check();
		await vi.advanceTimersByTimeAsync(RETRY_MIN_MS); // second failure → next wait doubles
		p.up = true;
		await s.check();
		p.up = false;
		await s.check();
		expect(s.nextRetryAt - Date.now()).toBe(RETRY_MIN_MS);
	});

	it('settle(true) bumps the generation for a reload; settle(false) just dismisses', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		s.settle(true); // not restored: no-op
		expect(s.generation).toBe(0);

		await s.check();
		p.up = true;
		await s.check();
		s.settle(true);
		expect(s.state).toBe('up');
		expect(s.generation).toBe(1);

		p.up = false;
		await s.check();
		p.up = true;
		await s.check();
		s.settle(false);
		expect(s.state).toBe('up');
		expect(s.generation).toBe(1);
	});

	it('releases waiters on recovery and skips the restored state for them', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await expect(s.whenReachable()).resolves.toBeUndefined(); // up: immediate
		await s.check();
		let released = false;
		void s.whenReachable().then(() => (released = true));
		await vi.advanceTimersByTimeAsync(RETRY_MIN_MS); // still down
		expect(released).toBe(false);
		p.up = true;
		await s.check();
		await Promise.resolve();
		expect(released).toBe(true);
		expect(s.state).toBe('up');
	});

	it('goes back down from restored', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		await s.check();
		p.up = true;
		await s.check();
		p.up = false;
		await s.check();
		expect(s.state).toBe('down');
	});
});

describe('probeBackend', () => {
	it('asks the version endpoint, uncached', async () => {
		const base = vi.fn(async () => Response.json({ version: '1' }));
		expect(await probeBackend(base)()).toBe(true);
		expect(base).toHaveBeenCalledWith(PROBE_URL, expect.objectContaining({ cache: 'no-store' }));
	});

	it('wants a JSON 2xx: a proxy error or HTML fallback is not the backend', async () => {
		expect(await probeBackend(async () => new Response('bad gateway', { status: 502 }))()).toBe(
			false
		);
		expect(
			await probeBackend(
				async () => new Response('<html>', { headers: { 'Content-Type': 'text/html' } })
			)()
		).toBe(false);
		expect(await probeBackend(async () => new Response(null))()).toBe(false);
	});
});

describe('watchBackend', () => {
	function setup(respond: (url: string) => Promise<Response>, probeUp = true) {
		const p = fakeProbe(probeUp);
		const status = new BackendStatus(p.probe);
		const base = vi.fn((input: RequestInfo | URL) => respond(String(input)));
		return { p, status, fetch: watchBackend(base as typeof fetch, ORIGIN, status), base };
	}

	it('leaves ordinary responses alone, errors included', async () => {
		for (const code of [200, 401, 404, 500]) {
			const { p, fetch } = setup(async () => new Response(null, { status: code }));
			expect((await fetch(`${ORIGIN}/api/x`)).status).toBe(code);
			expect(p.calls).toBe(0);
		}
	});

	it('probes on a gateway status and returns the response untouched', async () => {
		for (const code of [502, 503, 504]) {
			const { p, status, fetch } = setup(async () => new Response('gw', { status: code }), false);
			const res = await fetch(`${ORIGIN}/api/x`);
			expect(res.status).toBe(code);
			expect(await res.text()).toBe('gw');
			expect(p.calls).toBe(1);
			expect(status.state).toBe('down');
		}
	});

	it('keeps the backend up when its own 503 is a real answer (feature off)', async () => {
		const { status, fetch } = setup(
			async () => Response.json({ code: 'unavailable' }, { status: 503 }),
			true
		);
		await fetch(`${ORIGIN}/cairn.v1.SegmentService/ListSegments`);
		expect(status.state).toBe('up');
	});

	it('settles the status before the caller sees a network error', async () => {
		const { status, fetch } = setup(async () => {
			throw new TypeError('Failed to fetch');
		}, false);
		await expect(fetch('/api/stats')).rejects.toThrow('Failed to fetch');
		expect(status.reachable).toBe(false);
	});

	it('ignores aborted requests', async () => {
		const abort = new DOMException('aborted', 'AbortError');
		const { p, fetch } = setup(async () => {
			throw abort;
		}, false);
		await expect(fetch('/api/x')).rejects.toBe(abort);
		const ctl = new AbortController();
		ctl.abort();
		await expect(fetch('/api/x', { signal: ctl.signal })).rejects.toBe(abort);
		expect(p.calls).toBe(0);
	});

	it('passes cross-origin requests through unobserved', async () => {
		const { p, fetch } = setup(async () => {
			throw new TypeError('tiles down');
		}, false);
		await expect(fetch('https://tiles.example/0/0/0.pbf')).rejects.toThrow('tiles down');
		expect(p.calls).toBe(0);
	});
});

describe('whileReachable', () => {
	it('returns a result and rethrows errors while the backend is up', async () => {
		const s = new BackendStatus(fakeProbe(true).probe);
		expect(await whileReachable(async () => 7, s)).toBe(7);
		await expect(
			whileReachable(async () => {
				throw new Error('real API error');
			}, s)
		).rejects.toThrow('real API error');
	});

	it('waits out an outage and runs the work again', async () => {
		const p = fakeProbe(false);
		const s = new BackendStatus(p.probe);
		let attempts = 0;
		const work = async () => {
			attempts++;
			if (!p.up) {
				await s.check();
				throw new TypeError('Failed to fetch');
			}
			return 'user';
		};
		let result: string | undefined;
		void whileReachable(work, s).then((r) => (result = r));
		await vi.advanceTimersByTimeAsync(RETRY_MIN_MS * 3);
		expect(result).toBeUndefined();
		expect(attempts).toBe(1);
		p.up = true;
		await vi.advanceTimersByTimeAsync(RETRY_MIN_MS * 4);
		expect(result).toBe('user');
		expect(attempts).toBe(2);
	});
});

describe('loadFailure', () => {
	it('marks a failure as an outage only while the backend is down', async () => {
		const p = fakeProbe(true);
		const s = new BackendStatus(p.probe);
		expect(loadFailure(new Error('boom'), s)).toEqual({ outage: false, message: 'boom' });
		p.up = false;
		await s.check();
		expect(loadFailure('Failed to fetch', s)).toEqual({
			outage: true,
			message: 'Failed to fetch'
		});
	});
});

describe('failureText', () => {
	it('says an action did not happen during an outage, else gives the error', () => {
		expect(failureText({ outage: true, message: 'Failed to fetch' })).toBe(
			m.backend_action_unreachable()
		);
		expect(failureText({ outage: false, message: 'name taken' })).toBe('name taken');
		expect(failureText({ outage: false, message: '' })).toBe(m.action_failed());
	});
});

describe('installBackendWatch', () => {
	it('wraps fetch once and probes through the unwrapped fetch', async () => {
		const calls: string[] = [];
		const target = {
			location: { origin: ORIGIN },
			fetch: (async (input: RequestInfo | URL) => {
				const url = String(input);
				calls.push(url);
				if (url === PROBE_URL) return new Response('bad gateway', { status: 502 });
				throw new TypeError('Failed to fetch');
			}) as typeof fetch
		};
		const s = new BackendStatus(async () => true);
		installBackendWatch(target, s);
		const wrapped = target.fetch;
		installBackendWatch(target, s);
		expect(target.fetch).toBe(wrapped);

		await expect(target.fetch('/api/stats')).rejects.toThrow();
		// The probe hit the base fetch directly; a watched probe would deadlock.
		expect(calls).toEqual(['/api/stats', PROBE_URL]);
		expect(s.state).toBe('down');
	});

	it('defaults to the shared status', () => {
		expect(backend).toBeInstanceOf(BackendStatus);
		expect(backend.state).toBe('up');
	});
});
