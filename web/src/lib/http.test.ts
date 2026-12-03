import { describe, expect, it } from 'vitest';
import { ResponseError, ensureOk, fetchJSON, responseError } from './http';

describe('responseError', () => {
	it('uses a plain-text body (http.Error)', async () => {
		const err = await responseError(new Response('quota exceeded\n', { status: 429 }));
		expect(err).toBeInstanceOf(ResponseError);
		expect(err).toMatchObject({ status: 429, message: 'quota exceeded', name: 'ResponseError' });
	});

	it('uses the error (or message) field of a JSON body', async () => {
		expect(
			(await responseError(Response.json({ error: 'activity quota reached' }, { status: 403 })))
				.message
		).toBe('activity quota reached');
		expect((await responseError(Response.json({ message: 'nope' }, { status: 400 }))).message).toBe(
			'nope'
		);
	});

	it('keeps JSON without a message field, and broken JSON, as text', async () => {
		expect((await responseError(Response.json({ code: 7 }, { status: 400 }))).message).toBe(
			'{"code":7}'
		);
		const broken = new Response('{oops', {
			status: 500,
			headers: { 'Content-Type': 'application/json' }
		});
		expect((await responseError(broken)).message).toBe('{oops');
	});

	it('falls back to the status for an empty or unreadable body', async () => {
		expect((await responseError(new Response(null, { status: 502 }))).message).toBe('HTTP 502');
		const used = new Response('x', { status: 500 });
		await used.text();
		expect((await responseError(used)).message).toBe('HTTP 500');
	});
});

describe('ensureOk / fetchJSON', () => {
	it('passes 2xx through and throws otherwise', async () => {
		const ok = new Response('fine');
		expect(await ensureOk(ok)).toBe(ok);
		await expect(ensureOk(new Response('gone', { status: 410 }))).rejects.toMatchObject({
			status: 410,
			message: 'gone'
		});
	});

	it('decodes JSON from a 2xx and throws on an error status', async () => {
		const seen: unknown[] = [];
		const f = (async (input: RequestInfo | URL, init?: RequestInit) => {
			seen.push([String(input), init?.method]);
			return String(input) === '/ok'
				? Response.json({ a: 1 })
				: new Response('no', { status: 500 });
		}) as typeof fetch;
		expect(await fetchJSON<{ a: number }>('/ok', { method: 'POST' }, f)).toEqual({ a: 1 });
		await expect(fetchJSON('/bad', undefined, f)).rejects.toThrow('no');
		expect(seen).toEqual([
			['/ok', 'POST'],
			['/bad', undefined]
		]);
	});
});
