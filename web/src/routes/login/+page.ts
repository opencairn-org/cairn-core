import { redirect } from '@sveltejs/kit';
import { loadFailure } from '#lib/backend.svelte.js';
import { connectClients } from '#lib/connect.js';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ fetch, url, parent }) => {
	const { user } = await parent();
	if (user) {
		// Already authenticated — skip the login page.
		redirect(302, '/');
	}

	const clients = connectClients(fetch, url.origin);
	try {
		const res = await clients.auth.getLoginMethods({});
		return {
			passwordEnabled: res.passwordEnabled,
			webauthnEnabled: res.webauthnEnabled,
			oidcClients: res.oidcClients.map((c) => ({
				id: c.id,
				displayName: c.displayName
			})),
			failure: null
		};
	} catch (err) {
		// Unknown is not "none configured": the page shows the failure instead.
		console.warn('GetLoginMethods failed', err);
		return {
			passwordEnabled: false,
			webauthnEnabled: false,
			oidcClients: [],
			failure: loadFailure(err)
		};
	}
};
