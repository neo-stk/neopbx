<!--
  NeoPBX's console around every console page: the kit's Frame (rail, entry
  list, top bars, phone layout, Help, search, dialogs, toasts) with what
  only NeoPBX knows: the session guard and its idle warning, live events,
  the bell's notifications, the search's settings, actions and records,
  the "viewing as" bar, the tab title while viewing as someone and the
  attention count beside Admin Home.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { onImpersonationChange } from '#lib/api/impersonation.ts';
	import { changesHomeAttention } from '#lib/home/home.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { appPath } from '#lib/nav.ts';
	import { REVEAL_EVENT } from '#lib/settings/reveal-event.ts';
	import { settingEntries } from '#lib/settings/search.ts';
	import { homeBadge, refreshHomeBadge } from '#lib/state/home-badge.svelte.ts';
	import { liveUpdates } from '#lib/state/live-updates.svelte.ts';
	import { can, session } from '#lib/state/session.svelte.ts';
	import { theme } from '#lib/state/theme.svelte.ts';
	import Frame from '#lib/shell/Frame.svelte';
	import { activeAreaFor, findNavMatch } from '#lib/shell/nav-model.ts';
	import { embedded } from '#lib/shell/page.svelte.ts';
	import { viewedName, viewingTitle } from '#lib/shell/viewing-as.ts';
	import { searchActions } from './actions.ts';
	import { searchRecords } from './api.ts';
	import { onConsoleEvents, startLiveEvents, stopLiveEvents } from './live-events.svelte.ts';
	import {
		notificationFeed,
		onConsoleEvent,
		startNotifications,
		stopNotifications
	} from './notifications.svelte.ts';
	import { runAction } from './run-action.ts';
	import { dismissEnding, guard, staySignedIn, startGuard, stopGuard } from './session-guard.svelte.ts';
	import ViewingAs from './ViewingAs.svelte';

	let { children }: { children: Snippet } = $props();

	const match = $derived(findNavMatch(session.nav, appPath(page.url.pathname), page.url.searchParams));
	const shownArea = $derived(activeAreaFor(session.nav, match));

	/** "<page> - <app name>"; while viewing as someone, whose console it is comes first */
	function title(pageName: string): string {
		const base = pageName ? `${pageName} - ${session.appName}` : session.appName;
		return session.impersonation
			? viewingTitle(t('impersonation.tab_title', { username: viewedName(session.user) }), base)
			: base;
	}

	const search = $derived({
		settings: settingEntries({ t, can, owner: session.isOwner }),
		actions: searchActions({ can, dark: theme.shown === 'dark', t }),
		findRecords: searchRecords,
		onaction: runAction,
		onreveal: (id: string) => window.dispatchEvent(new CustomEvent(REVEAL_EVENT, { detail: id }))
	});

	/** The call flow editor fills the window; its own bar leads back */
	const wholeWindow = $derived(page.route.id === '/(console)/admin/incoming-calls/call-flows/[id]');
	const inAdminArea = $derived(!embedded && shownArea?.id === 'admin');
	const onAdminHome = $derived(appPath(page.url.pathname) === '/admin');

	$effect(() => {
		if (!inAdminArea || onAdminHome) return;
		let badgeTimer: ReturnType<typeof setTimeout> | undefined;
		if (!homeBadge.loaded) {
			untrack(() => void refreshHomeBadge());
		}
		const off = onConsoleEvents((e) => {
			if (liveUpdates.paused || !changesHomeAttention(e.type) || badgeTimer !== undefined) return;
			badgeTimer = setTimeout(() => {
				badgeTimer = undefined;
				void refreshHomeBadge();
			}, 500);
		});
		return () => {
			off();
			clearTimeout(badgeTimer);
		};
	});

	onMount(() => {
		startGuard(session.raw?.session_policy);
		const cleanups: (() => void)[] = [stopGuard];
		cleanups.push(onImpersonationChange(() => location.reload()));
		if (!embedded) {
			startNotifications();
			startLiveEvents();
			cleanups.push(stopNotifications, stopLiveEvents, onConsoleEvents(onConsoleEvent));
		}
		return () => cleanups.forEach((fn) => fn());
	});
</script>

<svelte:head
	>{#if session.raw?.branding.app_description}<meta
			name="description"
			content={session.raw.branding.app_description}
		/>{/if}</svelte:head
>

<Frame
	{search}
	notifications={notificationFeed}
	idle={{ guard, onstay: staySignedIn, ondismiss: dismissEnding }}
	{title}
	focus={wholeWindow}
	immersive={wholeWindow}
>
	{#snippet banner()}{#if session.impersonation}<ViewingAs />{/if}{/snippet}
	{@render children()}
</Frame>
