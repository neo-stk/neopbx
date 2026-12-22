<!--
  Lines › Outgoing rules (/admin/lines/outgoing-rules, route.view): the
  outgoing rules as readable lines ("Numbers starting with 00 go out over
  Main line, then Backup line") in the order the engine tries them, with
  Try a number; below, the rules for calls from certain callers and the
  blocked numbers, which used to be tabs of Call rules. The old addresses
  ?tab=inbound and ?tab=blocked open the page at their section. Emergency
  calls has its own tab under Lines.
-->
<script lang="ts">
	import { tick } from 'svelte';
	import { afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { listBridges, type Bridge } from '#lib/api/bridges.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listTrunks, type Trunk } from '#lib/api/trunks.ts';
	import BlockedTab from '#lib/callrules/BlockedTab.svelte';
	import InboundTab from '#lib/callrules/InboundTab.svelte';
	import OutboundTab from '#lib/callrules/OutboundTab.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, session } from '#lib/state/session.svelte.ts';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';

	const allowed = can('route.view');

	let trunks = $state.raw<Trunk[]>([]);
	let bridges = $state.raw<Bridge[]>([]);
	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		if (can('trunk.view')) {
			listTrunks(ctrl.signal).then(
				(list) => (trunks = list),
				() => (trunks = [])
			);
			listBridges(ctrl.signal).then(
				(list) => (bridges = list),
				() => (bridges = [])
			);
		}
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => (departments = [])
			);
		return () => ctrl.abort();
	});

	// An old link to a tab of Call rules opens the page at its section,
	// also after a redirect: the router puts the page at the top after a
	// navigation, so the scroll waits for it (#881)
	afterNavigate(() => {
		const tab = page.url.searchParams.get('tab');
		if (tab !== 'inbound' && tab !== 'blocked') return;
		void tick().then(() => document.getElementById(`rules-${tab}`)?.scrollIntoView({ block: 'start' }));
	});
</script>

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide call-rules-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'lines', t('server.nav.outgoing_rules'))}</h1>
		</div>
		<EntryTabs area="admin" entry="lines" />
		<ReadOnlyHint writes={['route.edit']} />
		<OutboundTab {trunks} {bridges} {departments} />
		<div id="rules-inbound" class="part">
			<InboundTab />
		</div>
		<div id="rules-blocked" class="part">
			<BlockedTab {departments} />
		</div>
	</div>
{/if}

<style>
	.part {
		scroll-margin-top: var(--space-6);
	}
</style>
