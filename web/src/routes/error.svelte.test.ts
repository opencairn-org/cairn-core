import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import ErrorPage from './+error.svelte';

const page = vi.hoisted(() => ({ status: 500, error: null as App.Error | null }));
vi.mock('$app/state', () => ({ page }));

describe('root error page', () => {
	it('shows a failed load with its message', () => {
		page.error = { status: 500, message: '[internal] db is down' };
		render(ErrorPage);
		expect(screen.getByText('Something went wrong')).toBeInTheDocument();
		expect(screen.getByText('[internal] db is down')).toBeInTheDocument();
	});

	it('shows an outage as the neutral note', () => {
		page.error = { status: 500, message: '[unavailable] HTTP 502', outage: true };
		render(ErrorPage);
		expect(screen.getByText(/while the server is unreachable/)).toBeInTheDocument();
		expect(screen.queryByText(/HTTP 502/)).not.toBeInTheDocument();
	});
});
