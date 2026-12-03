import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import LoadError from './LoadError.svelte';

describe('LoadError', () => {
	it('shows the neutral outage note, not the raw network error', () => {
		render(LoadError, { failure: { outage: true, message: 'Failed to fetch' } });
		expect(screen.getByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/Failed to fetch/)).not.toBeInTheDocument();
	});

	it('shows the server message for a real failure', () => {
		render(LoadError, { failure: { outage: false, message: 'db is down' }, inline: true });
		expect(screen.getByText(/db is down/)).toBeInTheDocument();
	});
});
