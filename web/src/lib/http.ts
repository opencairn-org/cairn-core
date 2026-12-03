// REST helpers that can't mistake a failed request for an answer: a non-2xx
// throws, carrying the server's own message, instead of falling through to
// an empty or default state.

export class ResponseError extends Error {
	override name = 'ResponseError';
	constructor(
		readonly status: number,
		message: string
	) {
		super(message);
	}
}

// The server's message: http.Error bodies are plain text, a few handlers
// answer JSON {"error": "..."}. Falls back to the status.
export async function responseError(res: Response): Promise<ResponseError> {
	const text = (await res.text().catch(() => '')).trim();
	let message = text;
	if ((res.headers.get('Content-Type') ?? '').includes('application/json')) {
		try {
			const body = JSON.parse(text) as { error?: unknown; message?: unknown };
			const field = body.error ?? body.message;
			if (typeof field === 'string' && field) message = field;
		} catch {
			// Not JSON after all: keep the raw text.
		}
	}
	return new ResponseError(res.status, message || `HTTP ${res.status}`);
}

// Throws a ResponseError unless the response is 2xx.
export async function ensureOk(res: Response): Promise<Response> {
	if (!res.ok) throw await responseError(res);
	return res;
}

// GETs (or sends, with init) and decodes JSON; throws on non-2xx.
export async function fetchJSON<T>(
	input: RequestInfo | URL,
	init?: RequestInit,
	fetchFn: typeof fetch = fetch
): Promise<T> {
	const res = await ensureOk(await fetchFn(input, init));
	return (await res.json()) as T;
}
