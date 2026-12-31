/**
 * The event log refreshes itself only on its first page. A refresh already
 * scheduled when the reader pages on must not pull them back.
 */
import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import type { WsEnvelope } from '#lib/ws/store.svelte.ts';

const handlers = new Set<(env: WsEnvelope) => void>();
vi.mock('#lib/ws/store.svelte.ts', () => ({
	ws: {
		on: (h: (env: WsEnvelope) => void) => {
			handlers.add(h);
			return () => handlers.delete(h);
		},
		onReconnect: () => () => {},
		subscribe: () => () => {}
	}
}));

const monitorEvents = vi.fn(async ({ offset }: { limit: number; offset: number }) => ({
	total: 60,
	items: [
		{
			id: `e${offset}`,
			monitorId: '1',
			status: 'down',
			at: '2026-01-01T00:00:00Z',
			message: `from ${offset}`
		}
	]
}));
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			monitorEvents: (o: { limit: number; offset: number }) => monitorEvents(o)
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { default: EventsWidget } = await import('./EventsWidget.svelte');

afterEach(() => vi.useRealTimers());

it('does not jump back to page 1 after the reader has paged on', async () => {
	vi.useFakeTimers();
	i18n.setLocale('en', { persist: false });
	render(EventsWidget);
	await vi.advanceTimersByTimeAsync(0);
	expect(screen.getByText('from 0')).toBeInTheDocument();

	for (const h of handlers) h({ type: 'state_change', topic: 'dashboard:all', data: {} });
	await fireEvent.click(screen.getByRole('button', { name: 'Next' }));
	await vi.advanceTimersByTimeAsync(0);
	expect(screen.getByText('from 25')).toBeInTheDocument();

	await vi.advanceTimersByTimeAsync(2000);
	expect(screen.getByText('from 25')).toBeInTheDocument();
});
