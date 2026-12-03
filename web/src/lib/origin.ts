// Whether a fetch input targets our own origin (relative URLs do).
export function isSameOrigin(input: RequestInfo | URL, origin: string): boolean {
	const href = typeof input === 'string' ? input : 'href' in input ? input.href : input.url;
	try {
		return new URL(href, origin).origin === origin;
	} catch {
		return false;
	}
}
