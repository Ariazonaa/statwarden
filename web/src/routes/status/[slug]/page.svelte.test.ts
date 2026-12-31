/**
 * Day and month bars are UTC buckets. Labelled in the visitor's zone, midnight
 * UTC falls on the previous day anywhere west of Greenwich, and a monthly bar
 * was named after the wrong month.
 */
import { afterEach, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import type { PublicPage } from '#lib/api/index.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/status/public'), params: { slug: 'public' } }
}));
vi.mock('#lib/ws/store.svelte.ts', () => ({
	ws: { connect: () => {}, subscribe: () => () => {}, on: () => () => {} }
}));

let bucket: 'hour' | 'day' | 'month';
let start: string;
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			publicStatusPage: async () =>
				({
					slug: 'public',
					title: 'Example',
					description: '',
					footer_text: '',
					theme: 'auto',
					allow_indexing: true,
					overall_status: 'operational',
					groups: [],
					ungrouped: [
						{
							id: 1,
							name: 'API',
							status: 'up',
							show_uptime: true,
							uptime: 1,
							heatmap: [{ start, date: start.slice(0, 10), status: 'up', uptime: 1 }]
						}
					],
					active_incidents: [],
					recent_incidents: [],
					maintenance: [],
					range: '90d',
					bucket,
					generated_at: '2026-03-15T12:00:00Z'
				}) as unknown as PublicPage
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { default: Page } = await import('./+page.svelte');

afterEach(() => i18n.setTimezone(null));

it.each([
	['day', '2026-03-01T00:00:00Z', /Mar 1\b/],
	['month', '2026-03-01T00:00:00Z', /Mar 2026/],
	// An hour is a moment, not a calendar day, and stays in the reader's zone.
	['hour', '2026-03-01T00:00:00Z', /Feb 28/]
] as const)('labels a %s bucket correctly west of Greenwich', async (b, s, want) => {
	bucket = b;
	start = s;
	i18n.setLocale('en', { persist: false });
	i18n.setTimezone('America/New_York');
	const { container } = render(Page);
	await screen.findByText('API');
	expect(container.querySelector('.strip-scroll')!.innerHTML).toMatch(want);
});
