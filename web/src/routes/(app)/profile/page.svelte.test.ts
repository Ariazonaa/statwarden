/**
 * Linking a sign-in provider asks for the password first. The dialog is driven
 * by which provider was clicked, so dismissing it has to clear that too, and a
 * wrong password has to stay on screen.
 */
import { beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/profile?s=identities'), params: {} }
}));

const linkOidc = vi.fn();
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			oidcProviders: async () => [{ id: 'idp', displayName: 'Example ID' }],
			listIdentities: async () => [],
			linkOidc: (...a: unknown[]) => linkOidc(...a)
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { default: Page } = await import('./+page.svelte');

beforeEach(() => {
	Element.prototype.scrollIntoView = () => {};
	i18n.setLocale('en', { persist: false });
	session.setUser({
		id: '1',
		username: 'ops',
		email: 'ops@example.com',
		role: 'admin',
		totpEnabled: false,
		disabled: false,
		createdAt: '2026-01-01T00:00:00Z'
	});
});

const openDialog = async () => {
	await fireEvent.click(await screen.findByRole('button', { name: 'Link Example ID' }));
	return screen.findByRole('dialog');
};

/**
 * Whether the dialog is on its way out. jsdom never finishes the closing
 * transition, so the panel stays in the DOM; Svelte marks the leaving scrim
 * inert and clears that when the dialog comes back.
 */
const closing = (dialog: HTMLElement) =>
	(dialog.parentElement!.firstElementChild as HTMLElement).inert === true;

it('opens again for the same provider after being cancelled', async () => {
	render(Page);
	const dialog = await openDialog();
	await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
	await waitFor(() => expect(closing(dialog)).toBe(true));
	await fireEvent.click(screen.getByRole('button', { name: 'Link Example ID' }));
	await waitFor(() => expect(closing(dialog)).toBe(false));
});

it('keeps the dialog open and says so when the password was wrong', async () => {
	linkOidc.mockRejectedValueOnce({ title: 'Forbidden', status: 403 });
	render(Page);
	const dialog = await openDialog();
	await fireEvent.input(dialog.querySelector('input')!, { target: { value: 'nope' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
	await waitFor(() => expect(linkOidc).toHaveBeenCalledTimes(1));
	expect(await screen.findByText(/That did not match/)).toBeInTheDocument();
	expect(closing(dialog)).toBe(false);
});
