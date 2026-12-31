<!--
  Sign in as: the kit's bar with NeoPBX's session. Extend asks the server
  for 15 more minutes once; Stop and the end of the time load the console
  again as the admin, on the start page.
-->
<script lang="ts">
	import {
		announceImpersonationChange,
		extendImpersonation,
		stopImpersonation
	} from '#lib/api/impersonation.ts';
	import ViewingAsBanner from '#lib/shell/ViewingAsBanner.svelte';
	import { viewedName } from '#lib/shell/viewing-as.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { PERMISSION_KEY } from '#lib/people/labels.ts';
	import { session } from '#lib/state/session.svelte.ts';

	const imp = $derived(session.impersonation);
	/** What the person may do and this session may not, as the admin may not */
	const leftOut = $derived((imp?.left_out ?? []).map((p) => (PERMISSION_KEY[p] ? t(PERMISSION_KEY[p]) : p)));

	function back() {
		announceImpersonationChange();
		location.assign(link('/'));
	}

	async function stop() {
		try {
			await stopImpersonation();
		} catch {
			/* Over already: loading again shows the admin */
		}
		back();
	}

	async function extend() {
		const current = session.impersonation;
		if (!current) return;
		const s = await extendImpersonation();
		session.impersonation = { ...current, expires_at: s.expires_at, can_extend: s.can_extend };
	}

	$effect(() => {
		if (!imp) return;
		document.querySelector('.viewing-banner')?.setAttribute('data-theme-protected', '');
	});
</script>

{#if imp}
	<ViewingAsBanner
		username={viewedName(session.user)}
		expiresAt={imp.expires_at}
		serverNow={imp.server_now}
		canExtend={imp.can_extend}
		extendMinutes={15}
		onextend={extend}
		onstop={stop}
		onexpire={back}
	/>
	{#if leftOut.length}
		<p class="left-out" data-theme-protected>
			{t('impersonation.left_out', { rights: leftOut.join(', ') })}
		</p>
	{/if}
{/if}

<style>
	.left-out {
		margin: 0;
		padding: var(--space-2) var(--page-pad);
		color: var(--text-muted);
	}
</style>
