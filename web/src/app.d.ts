// See https://svelte.dev/docs/kit/types#app.d.ts
declare global {
	namespace App {
		// interface Locals {}
		interface Error {
			message: string;
			// Set by handleError (hooks.client.ts): the load failed because the
			// backend was unreachable, which the banner already explains.
			outage?: boolean;
		}
		// interface PageData {}
		// interface PageState {}
		// interface Platform {}
	}
}

export {};
