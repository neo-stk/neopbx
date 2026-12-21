<!--
  The error page's content: heading and sentence
  for 403, 404 or 500, what to do next, and the way on: the start page by
  its name when signed in ("Go to Live"), the sign-in page otherwise; Try again (reload) after a server
  error, or after the connection dropped while the page's own code loaded (`connection`). While a call
  is up in the tab or a page has unsaved changes (keep-page.ts), Try again moves inside the app instead,
  since a reload would end the call or lose the changes. A 403 may carry the route's own title and message (guest links
  pass the server's reason). Signed in, a 403 says who you are.
  `standalone`: outside the console shell, with the console's name above.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { pageKept } from '#lib/state/keep-page.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';

	interface Props {
		status: number;
		/** A page's own code did not arrive: the connection dropped, not the server */
		connection?: boolean;
		title?: string;
		message?: string;
		/** Development builds only: the server's error text */
		details?: string;
		/** The account and its role's name in the console language */
		user?: { username: string; roleLabel: string } | null;
		standalone?: boolean;
		appName?: string;
		/** Where the way on leads when signed in: the start page, and its name for "Go to Home" */
		home?: string;
		homeText?: string;
	}

	let {
		status,
		connection = false,
		title = '',
		message = '',
		details = '',
		user = null,
		standalone = false,
		appName = '',
		home = link('/'),
		homeText = ''
	}: Props = $props();

	const kind = $derived(
		connection ? 'connection' : status === 403 ? 'forbidden' : status === 404 ? 'not_found' : 'server_error'
	);
	const routeMessage = $derived(kind === 'forbidden' ? message : '');
	const routeTitle = $derived(routeMessage ? title : '');
	const keys = {
		connection: ['errors.connection_title', 'errors.connection_message'],
		forbidden: ['errors.forbidden_title', 'errors.forbidden_message'],
		not_found: ['errors.not_found_title', 'errors.not_found_message'],
		server_error: ['errors.server_error_title', 'errors.server_error_message']
	} as const;
	const heading = $derived(routeTitle || t(keys[kind][0]));
	const text = $derived(routeMessage || t(keys[kind][1]));
	const roleLabel = $derived(user?.roleLabel ?? '');
	/** "You are signed in as {user} with the role {role}.", the name in bold */
	const signedInParts = $derived.by(() => {
		const sentence = t('errors.signed_in_as', { role: roleLabel });
		const at = sentence.indexOf('{user}');
		return at < 0 ? null : [sentence.slice(0, at), sentence.slice(at + '{user}'.length)];
	});

	function tryAgain() {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (pageKept()) void goto(location.href, { invalidateAll: true });
		else location.reload();
	}
</script>

{#snippet body()}
	<div class="error-page">
		<div class="page-head">
			<h1>{heading}</h1>
			<p class="page-description">{text}</p>
		</div>
		<div class="error-next">
			{#if kind === 'forbidden' && !routeMessage && user && signedInParts}
				<p class="error-note">{signedInParts[0]}<strong>{user.username}</strong>{signedInParts[1]}</p>
			{:else if kind === 'server_error'}
				<p class="error-note">{t('errors.server_error_log')}</p>
			{/if}
			{#if kind === 'server_error' && details}
				<CodeBlock title={t('errors.error_details')} code={details} />
			{/if}
			<div class="page-actions">
				{#if kind === 'server_error' || kind === 'connection'}
					<Button variant="primary" onclick={tryAgain}>{t('errors.try_again')}</Button>
				{/if}
				{#if user}
					<Button
						href={home}
						variant={kind === 'server_error' || kind === 'connection' ? 'secondary' : 'primary'}
						>{homeText ? t('errors.go_to', { page: homeText }) : t('errors.go_start')}</Button
					>
				{:else}
					<Button
						href={link('/login')}
						variant={kind === 'server_error' || kind === 'connection' ? 'secondary' : 'primary'}
						>{t('errors.go_sign_in')}</Button
					>
				{/if}
			</div>
		</div>
	</div>
{/snippet}

{#if standalone}
	<main class="error-main">
		{#if appName}<p class="error-brand">{appName}</p>{/if}
		{@render body()}
	</main>
{:else}
	<div class="page">{@render body()}</div>
{/if}

<style>
	.error-page,
	.error-note {
		max-width: var(--measure);
	}
	.error-next {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		margin-top: var(--space-5);
	}
	.error-main {
		max-width: calc(var(--measure) + 2 * var(--space-4));
		margin: 0 auto;
		padding: 12vh var(--space-4) var(--space-6);
	}
	.error-brand {
		margin-bottom: var(--space-6);
		font-weight: 700;
	}
	@media (max-width: 640px) {
		.error-main {
			padding-top: var(--space-6);
		}
	}
</style>
