<!--
  An error page anywhere in the app: signed-in people get it inside the
  console shell, so the navigation stays; everyone else gets the
  standalone page with the console's name. The boot script says whether
  the request had a session; then the console starts (unless it already
  has), otherwise the strings alone.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import Shell from '#lib/shell/Shell.svelte';
	import { defaultPage } from '#lib/shell/nav-model.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { session, startSession } from '#lib/state/session.svelte.ts';
	import { initTheme } from '#lib/state/theme.svelte.ts';
	import { bootObject, dropEarlySession, publicPage, startPublic } from './boot.svelte.ts';
	import ErrorView from './ErrorView.svelte';
	import StartError from './StartError.svelte';

	interface Props {
		status: number;
		title?: string;
		message?: string;
		details?: string;
		/** A page's own code did not arrive: the connection dropped, not the server */
		connection?: boolean;
	}

	let { status, title, message, details, connection = false }: Props = $props();

	let phase = $state<'starting' | 'console' | 'standalone' | 'failed'>(
		session.ready ? 'console' : 'starting'
	);
	let appName = $state('');

	onMount(() => {
		if (phase !== 'starting') return;
		void (async () => {
			const boot = bootObject();
			// Visitors without a session never send a session request that the server refuses
			if (boot?.signed_in) {
				try {
					await startSession();
					if (session.raw)
						initTheme(session.raw.branding.theme_mode, session.raw.palettes, session.raw.user.theme);
					phase = 'console';
					return;
				} catch {
					/* the session ended meanwhile: the standalone page */
				}
			}
			dropEarlySession();
			appName = boot?.app_name ?? '';
			await standalone();
		})();
	});

	/** The page without the console, once its strings are there */
	async function standalone() {
		if (!publicPage.ready) await startPublic();
		phase = publicPage.ready ? 'standalone' : 'failed';
	}

	const user = $derived(
		session.user ? { username: session.user.username, roleLabel: session.user.role_label } : null
	);
	const errorTitle = $derived(
		t(
			connection
				? 'errors.connection_title'
				: status === 403
					? 'errors.forbidden_title'
					: status === 404
						? 'errors.not_found_title'
						: 'errors.server_error_title'
		)
	);

	// Inside the console the shell writes the document title: it names the error too
	$effect(() => {
		if (phase === 'console') setPageTitle(errorTitle);
	});
</script>

<svelte:head>
	{#if phase === 'console' || phase === 'standalone'}
		<title>{errorTitle}{appName || session.appName ? ` - ${appName || session.appName}` : ''}</title>
	{/if}
</svelte:head>

{#if phase === 'console'}
	{@const start = defaultPage(session.nav)}
	<Shell
		><ErrorView
			{status}
			{connection}
			{title}
			{message}
			{details}
			{user}
			home={link(start.href)}
			homeText={start.text}
		/></Shell
	>
{:else if phase === 'standalone'}
	<ErrorView {status} {connection} {title} {message} {details} standalone {appName} />
{:else if phase === 'failed'}
	<StartError onretry={standalone} />
{/if}
