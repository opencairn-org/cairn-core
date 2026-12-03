import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import Page from './+page.svelte';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/login') } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), refreshAll: vi.fn() }));

const base = { passwordEnabled: false, webauthnEnabled: false, oidcClients: [], failure: null };
const renderWith = (data: object) =>
	render(Page, { props: { data: { ...base, ...data } as never } });

describe('Login page', () => {
	it('shows the password form when enabled', () => {
		renderWith({ passwordEnabled: true });
		expect(screen.getByLabelText('Password')).toBeInTheDocument();
	});

	it('says "no sign-in methods" only when the server said so', () => {
		renderWith({});
		expect(screen.getByText(/No sign-in methods configured/)).toBeInTheDocument();
	});

	it('an outage is not "no sign-in methods configured"', () => {
		renderWith({ failure: { outage: true, message: 'Failed to fetch' } });
		expect(screen.getByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/No sign-in methods configured/)).not.toBeInTheDocument();
	});

	it('a backend error shows its message', () => {
		renderWith({ failure: { outage: false, message: '[internal] database is down' } });
		expect(screen.getByText(/database is down/)).toBeInTheDocument();
		expect(screen.queryByText(/No sign-in methods configured/)).not.toBeInTheDocument();
	});
});
