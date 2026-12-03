import type { ClientInit, HandleClientError } from '@sveltejs/kit/hooks';
import { mount } from 'svelte';
import { backend, installBackendWatch } from '#lib/backend.svelte.js';
import { installFetchTracking } from '#lib/loading.svelte.js';
import BackendBanner from '#lib/components/BackendBanner.svelte';

// Runs before the first navigation, so every request — load functions
// included — feeds the global loading indicator and the backend watch.
// The watch goes first: its probe then uses the unwrapped fetch, which the
// loading bar doesn't count.
export const init: ClientInit = () => {
	installBackendWatch();
	installFetchTracking();
	mount(BackendBanner, { target: document.body });
};

// A load that throws unexpectedly lands on +error.svelte. The watch has
// settled reachability by then, so the page can tell an outage from a real
// failure. The SPA runs in the user's own browser, so the API's message is
// theirs to see — more useful than "Internal Error". error(404, …) and other
// deliberate errors keep SvelteKit's defaults.
export const handleError: HandleClientError = (caught) => {
	if (caught.kind !== 'unknown') return;
	console.error(caught.error);
	const { error } = caught;
	return {
		...(error instanceof Error && error.message && { message: error.message }),
		outage: !backend.reachable
	};
};
