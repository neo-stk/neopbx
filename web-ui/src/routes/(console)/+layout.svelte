<!--
  Pages behind sign-in. Starts the console (session, strings, theme, my
  status), then draws the shell around the page. While it starts, an empty
  frame in the shell's shape (no text: the strings are not there yet);
  when it fails, one sentence and Try again. Refused for the server's rate
  limit (429), it says so with the wait from Retry-After and tries again by
  itself then (#802). Without an answer from the server it says the server
  cannot be reached and tries again by itself, with a growing pause (#974).
  Nobody signed in: the sign-in page, with the way back
  here.
-->
<script lang="ts">
	import { promptAddressOnce } from '#lib/account/address-prompt.ts';
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import { savedLanguage, tf } from '#lib/i18n/i18n.svelte.ts';
	import { loadingConsoleText, rateLimitedText, unreachableText } from '#lib/i18n/loading.ts';
	import { appPath } from '#lib/nav.ts';
	import {
		session,
		sectionDenied,
		startRefusedByAddress,
		startRefusedFor,
		startUnreachableFor,
		startSession
	} from '#lib/state/session.svelte.ts';
	import { initPresence } from '#lib/state/presence.svelte.ts';
	import { initTheme } from '#lib/state/theme.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import Shell from '#lib/shell/Shell.svelte';
	import { goLogin } from '#lib/shell/session-guard.svelte.ts';

	let { children }: { children: Snippet } = $props();

	let starting = $state(false);
	let again: ReturnType<typeof setTimeout> | undefined;
	/** Failed tries in a row without an answer: the pause before the next grows with them (#974) */
	let unanswered = 0;

	async function start() {
		clearTimeout(again);
		starting = true;
		// The last sentence stays while it tries again, so the screen does not flash
		try {
			await startSession();
			session.error = null;
			unanswered = 0;
			const boot = session.raw;
			if (boot) initTheme(boot.branding.theme_mode, boot.palettes, boot.user.theme);
			initPresence();
			void promptAddressOnce();
		} catch (err) {
			if (err instanceof ApiError && err.status === 401) {
				goLogin(err.code);
				return;
			}
			const wait = startRefusedFor(err);
			if (wait !== null) {
				const byAddress = startRefusedByAddress(err);
				session.error = tf(
					byAddress ? 'shell.rate_limited_address' : 'shell.rate_limited',
					rateLimitedText(savedLanguage(), globalThis.navigator?.languages ?? [], wait, byAddress),
					{ seconds: wait }
				);
				again = setTimeout(() => void start(), wait * 1000);
				return;
			}
			// No answer from the server: say so and try again by itself, with a growing pause (#974)
			const pause = startUnreachableFor(err, unanswered);
			if (pause !== null) {
				unanswered++;
				session.error = tf(
					'shell.unreachable',
					unreachableText(savedLanguage(), globalThis.navigator?.languages ?? [], pause),
					{ seconds: pause }
				);
				again = setTimeout(() => void start(), pause * 1000);
				return;
			}
			const failed = tf('shell.start_failed', 'The console could not start.');
			session.error =
				err instanceof ApiError && err.status !== 0 && err.status !== 200
					? `${failed} (HTTP ${err.status})`
					: failed;
		} finally {
			starting = false;
		}
	}

	// The start frame is only shapes: screen readers hear that the console
	// loads, in the browser's language before the strings are there (#635)
	const loadingText = $derived(
		tf('shell.loading_console', loadingConsoleText(savedLanguage(), globalThis.navigator?.languages ?? []))
	);
	onMount(() => {
		announce(loadingText);
		void start();
		return () => clearTimeout(again);
	});

	// The page's panel access section decides can() there and whether it opens
	// at all, as the server's guard does for a page load
	const path = $derived(appPath(page.url.pathname));
	$effect.pre(() => {
		session.path = path;
	});
	const denied = $derived(sectionDenied(path));
</script>

{#if session.ready}
	<Shell
		>{#if denied}<NoAccess />{:else}{@render children()}{/if}</Shell
	>
{:else if session.error}
	<div class="start-error" role="alert">
		<p>{session.error}</p>
		<Button onclick={() => void start()} busy={starting}>{tf('errors.try_again', 'Try again')}</Button>
	</div>
{:else}
	<div class="start-frame" aria-busy="true">
		<p class="sr-only">{loadingText}</p>
		<div class="frame-rail"></div>
		<div class="frame-nav"></div>
		<div class="frame-main"><div class="frame-topbar"></div></div>
	</div>
{/if}

<style>
	.start-frame {
		display: flex;
		min-height: 100vh;
		min-height: 100dvh;
	}
	.frame-rail {
		flex: none;
		width: var(--rail-w);
		border-inline-end: 1px solid var(--np-line);
		background: var(--np-rail);
	}
	.frame-nav {
		flex: none;
		width: var(--nav-w);
		border-inline-end: 1px solid var(--np-line);
		background: var(--np-bg);
	}
	.frame-main {
		flex: 1;
	}
	.frame-topbar {
		height: var(--topbar-h);
		border-bottom: 1px solid var(--np-line);
	}
	@media (max-width: 767px) {
		.frame-rail,
		.frame-nav {
			display: none;
		}
	}
	.start-error {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
		max-width: var(--measure);
		padding: var(--space-7) var(--page-pad);
	}
	.start-error p {
		color: var(--danger);
	}
</style>
