<!--
  Emergency calls (/admin/lines/emergency, route.view): the emergency
  route of the server and each department.
-->
<script lang="ts">
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listTrunks, type Trunk } from '#lib/api/trunks.ts';
	import EmergencyTab from '#lib/callrules/EmergencyTab.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, session } from '#lib/state/session.svelte.ts';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';

	const allowed = can('route.view');
	let trunks = $state.raw<Trunk[]>([]);
	let departments = $state.raw<Department[]>([]);

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		if (can('trunk.view'))
			listTrunks(ctrl.signal).then(
				(list) => (trunks = list),
				() => (trunks = [])
			);
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => (departments = [])
			);
		return () => ctrl.abort();
	});
</script>

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide emergency-calls-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'lines', t('server.nav.emergency'))}</h1>
		</div>
		<EntryTabs area="admin" entry="lines" />
		<ReadOnlyHint writes={['route.edit']} />
		<EmergencyTab {trunks} {departments} />
	</div>
{/if}
