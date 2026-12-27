<!--
  Call rules › Emergency calls (route.view): the emergency numbers of the
  server's country (from its number plan, read-only), the server's
  emergency trunk and caller ID (trunk.edit, a system role), each
  department's own (route.edit in that department), the ring time per
  line before an emergency call tries the next, where the phones are and
  who is told about an emergency call (EmergencyPlaces, trunk.edit), a
  plain warning when emergency calls have no way out, and the emergency
  dry run. Emergency
  calls skip every rule, block and limit (docs/calling.md); the failsafe
  dialplan takes the same data.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		getEmergency,
		setDepartmentEmergency,
		setEmergency,
		type DepartmentEmergency,
		type Emergency
	} from '#lib/api/callrules.ts';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import type { Trunk } from '#lib/api/trunks.ts';
	import { formatNumber, formatWords, regionName } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import { emergencySiteCallerText, emergencyStatement } from '#lib/lines/lines.ts';
	import { link } from '#lib/nav.ts';
	import { dialCodeLabel } from '#lib/dialcodes/dialcodes.ts';
	import { toE164 } from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { changedRingSeconds } from './callrules.ts';
	import EmergencyPlaces from './EmergencyPlaces.svelte';
	import TryNumber from './TryNumber.svelte';

	// A dial code as people know it: with the console's word for its
	// feature where there is one (*31 (Away)), else the code alone.
	const dialCode = (c: { code: string; feature: string }) => dialCodeLabel(c, null, t);

	let { trunks, departments }: { trunks: Trunk[]; departments: Department[] } = $props();

	const canServer = canWrite('trunk.edit');
	const canDept = canWrite('route.edit');

	let emergency = $state.raw<Emergency | null>(null);
	let loadError = $state<string | null>(null);

	async function load() {
		try {
			emergency = await getEmergency();
			server.reset(serverValues(emergency));
			loadError = null;
		} catch (err) {
			loadError =
				err instanceof ApiError && err.status === 403 ? err.message : t('callrules.emergency_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const trunkName = (id: string) => trunks.find((x) => x.id === id)?.name ?? id;
	const trunkOptions = $derived([
		{ value: '', label: t('callrules.emergency_any_trunk') },
		...trunks.map((x) => ({
			value: x.id,
			label: x.enabled ? x.name : t('callrules.trunk_off_name', { name: x.name })
		}))
	]);

	// The ring time per line of emergency calls (#2264), as the server
	// bounds it (NEOPBX_EMERGENCY_RING_SECONDS)
	const RING_MIN = 15;
	const RING_MAX = 120;
	const ringSeconds = (text: string) => {
		const n = Number(text.trim());
		return /^\d+$/.test(text.trim()) && n >= RING_MIN && n <= RING_MAX ? n : null;
	};
	const serverValues = (e: Emergency) => ({
		trunk_id: e.trunk_id,
		caller_id: e.caller_id,
		ring_seconds: String(e.ring_seconds)
	});

	const server = createForm({
		initial: { trunk_id: '', caller_id: '', ring_seconds: '' },
		validate: (v) => ({
			caller_id:
				(v.trunk_id && !v.caller_id.trim()) || (v.caller_id.trim() && !toE164(v.caller_id))
					? t('callrules.caller_id_required')
					: undefined,
			ring_seconds: ringSeconds(v.ring_seconds) === null ? t('callrules.emergency_ring_invalid') : undefined
		}),
		submit: async (v) => {
			emergency = await setEmergency({
				trunk_id: v.trunk_id,
				caller_id: v.caller_id.trim() ? (toE164(v.caller_id) ?? '') : '',
				ring_seconds: changedRingSeconds(v.ring_seconds, emergency?.ring_seconds)
			});
			toast.success(t('callrules.emergency_saved'));
			return serverValues(emergency);
		}
	});

	/** What an emergency call does, in sentences, from the engine's own decision (GET /api/emergency) */
	const deptName = (id: string) => departments.find((d) => d.id === id)?.name ?? id;
	const statement = $derived(
		emergency ? emergencyStatement(emergency, trunkName, deptName, phoneText, t, tn) : null
	);
	const serverRoute = $derived(emergency?.routes.find((r) => r.department_id === '') ?? null);
	const gap = $derived(serverRoute?.gap ?? '');
	/** Up to ten items and how many more, for the grouped clash lines */
	const firstTen = (items: string[]) =>
		formatWords(
			items.length > 10
				? [...items.slice(0, 10), t('callrules.more_items', { count: formatNumber(items.length - 10) })]
				: items
		);
	const moreCallers = $derived(emergency ? emergency.callers_total - emergency.callers.length : 0);
	// A site with its own country (P156): what its emergency numbers go
	// out over, and which of them still reach someone when that line is
	// down (those the server's country shares, over the other lines).
	const SITE_LINE_KEY = {
		none: 'lines.emergency_site_line_none',
		off: 'lines.emergency_site_line_off',
		down: 'lines.emergency_site_line_down'
	} as const;
	type SiteRow = { id: string; text: string; down: string; off: string };
	function siteRow(s: Emergency['sites'][number], e: Emergency): SiteRow {
		const country = regionName(s.country, s.country);
		const site = s.name;
		if (s.line !== 'ok') {
			// The department's line is gone, off or not signed in: the
			// site's own numbers reach nobody (P156a).
			return {
				id: s.site_id,
				text: '',
				down: '',
				off: t(SITE_LINE_KEY[s.line], {
					site,
					country,
					department: s.department_id ? deptName(s.department_id) : '',
					line: s.trunk_id ? trunkName(s.trunk_id) : '',
					numbers: formatWords(s.unreached)
				})
			};
		}
		const shared = s.numbers.filter((n) => e.numbers.includes(n));
		const down = shared.length
			? tn('lines.emergency_site_down_one', 'lines.emergency_site_down_other', shared.length, {
					numbers: formatWords(shared),
					country: regionName(e.country, e.country)
				})
			: t('lines.emergency_site_down_none');
		return {
			id: s.site_id,
			text: t('lines.emergency_site', {
				site,
				country,
				numbers: s.numbers.join(t('lines.emergency_or')),
				line: trunkName(s.trunk_id)
			}),
			down,
			off: ''
		};
	}
	const siteRows = $derived.by(() => {
		const e = emergency;
		return e ? e.sites.map((s) => siteRow(s, e)) : [];
	});
	// What phones at each site show for emergency calls, and why (#1859)
	const siteCallers = $derived(
		(emergency?.site_caller_ids ?? []).map((s) => ({
			id: s.site_id,
			text: emergencySiteCallerText(s, deptName, phoneText, t)
		}))
	);
	// The site rows join the departments' list when the page shows one.
	const routesShown = $derived(
		gap !== 'none' && !!statement?.top && (statement.departments.length > 0 || statement.callers.length > 0)
	);

	/* ── Departments ── */

	type Row = { department: Department; own: DepartmentEmergency | null };
	const rows = $derived<Row[]>(
		departments.map((d) => ({
			department: d,
			own: emergency?.departments.find((x) => x.department_id === d.id) ?? null
		}))
	);

	let editing = $state<Department | null>(null);
	const dept = createForm({
		initial: { trunk_id: '', caller_id: '' },
		validate: (v) => ({
			caller_id: v.caller_id.trim() && !toE164(v.caller_id) ? t('callrules.caller_id_invalid') : undefined
		}),
		submit: async (v) => {
			if (!editing) return;
			emergency = await setDepartmentEmergency(editing.id, {
				trunk_id: v.trunk_id,
				caller_id: v.caller_id.trim() ? (toE164(v.caller_id) ?? '') : ''
			});
			toast.success(t('callrules.emergency_dept_saved', { name: editing.name }));
			editing = null;
		}
	});

	function edit(d: Department, own: DepartmentEmergency | null) {
		dept.reset({ trunk_id: own?.trunk_id ?? '', caller_id: own?.caller_id ?? '' });
		editing = d;
	}

	const columns = $derived<Column<Row>[]>([
		{ id: 'department', label: t('callrules.department'), cell: deptCell, primary: true },
		{ id: 'trunk', label: t('callrules.emergency_trunk'), cell: trunkCell },
		{ id: 'caller', label: t('callrules.emergency_caller_id'), cell: callerCell },
		...(canDept
			? [
					{
						id: 'actions',
						label: t('callrules.actions'),
						labelHidden: true,
						cell: editCell,
						align: 'actions'
					} as Column<Row>
				]
			: [])
	]);
</script>

{#snippet sites()}
	{#each siteRows as s (s.id)}
		<li>
			{#if s.text}<p>{s.text}</p>{/if}
			{#if s.down}<p>{s.down}</p>{/if}
			{#if s.off}<p class="site-off">{s.off}</p>{/if}
		</li>
	{/each}
	{#each siteCallers as s (s.id)}
		<li><p>{s.text}</p></li>
	{/each}
	<!-- A phone takes its site's caller ID, line and country wherever it is (#2284) -->
	{#if siteRows.length || siteCallers.length}
		<li><p class="more">{t('sites.emergency_by_assignment')}</p></li>
	{/if}
{/snippet}

{#snippet numbersValue()}{formatWords(emergency?.numbers ?? [])}{/snippet}
{#snippet deptCell(r: Row)}{r.department.name}{/snippet}
{#snippet trunkCell(r: Row)}{#if r.own?.trunk_id}{trunkName(r.own.trunk_id)}{:else}<Empty
			word={t('callrules.emergency_server_value')}
		/>{/if}{/snippet}
{#snippet callerCell(r: Row)}{#if r.own?.caller_id}{phoneText(r.own.caller_id)}{:else}<Empty
			word={t('callrules.emergency_server_value')}
		/>{/if}{/snippet}
{#snippet editCell(r: Row)}<Button
		size="sm"
		variant="ghost"
		icon={ICONS.edit}
		onclick={() => edit(r.department, r.own)}>{t('callrules.edit')}</Button
	>{/snippet}

{#if loadError}
	<States kind="error" message={loadError} onretry={() => void load()} />
{:else if !emergency}
	<States kind="loading" message={t('callrules.loading')} />
{:else}
	<section class="section what" aria-labelledby="emergency-what-title">
		<h2 id="emergency-what-title">{t('lines.emergency_what_title')}</h2>
		{#if emergency.number_clashes.length}
			<Notice
				tone="warning"
				message={tn(
					'lines.emergency_number_clashes_one',
					'lines.emergency_number_clashes_other',
					emergency.number_clashes.length,
					{
						numbers: firstTen(emergency.number_clashes.map((c) => `${c.number} (${c.emergency})`))
					}
				)}
			/>
		{/if}
		{#if emergency.dial_code_clashes.length}
			<Notice tone="warning" class="dial-code-clash">
				{tn(
					'lines.emergency_dial_code_clashes_one',
					'lines.emergency_dial_code_clashes_other',
					emergency.dial_code_clashes.length,
					{
						codes: firstTen(emergency.dial_code_clashes.map(dialCode))
					}
				)}
				<a href={link('/admin/lines/dial-codes')}>{t('lines.emergency_dial_codes_link')}</a>
			</Notice>
		{/if}
		{#if gap === 'none' || !statement?.top}
			<Notice tone="danger" title={t('callrules.gap_none_title')} message={t('lines.emergency_none')} />
		{:else}
			<p class="statement">{statement.top} {t('lines.emergency_skips')}</p>
			{#if statement.topLastResort}<p class="statement">{statement.topLastResort}</p>{/if}
			{#if statement.topOutgoingOff}<p class="statement">{statement.topOutgoingOff}</p>{/if}
			{#if statement.topHiding}<p class="statement">{statement.topHiding}</p>{/if}
			{#if canServer && gap === 'no_trunk_set'}
				<Notice tone="warning" message={t('lines.emergency_no_trunk_set')} />
			{:else if canServer && gap === 'trunk_off'}
				<Notice tone="warning" message={t('lines.emergency_trunk_off')} />
			{/if}
			{#if statement.departments.length || statement.callers.length}
				<ul class="routes">
					{#each statement.departments as d (d.id)}
						<li>
							<p>{d.text}</p>
							{#if d.lastResort}<p>{d.lastResort}</p>{/if}
							{#if d.outgoingOff}<p>{d.outgoingOff}</p>{/if}
							{#if d.hiding}<p>{d.hiding}</p>{/if}
							{#if d.off}<p class="off">{d.off}</p>{/if}
						</li>
					{/each}
					{#if statement.callers.length}
						<li>
							<details class="callers">
								<summary
									>{tn(
										'lines.emergency_callers_one',
										'lines.emergency_callers_other',
										emergency.callers_total
									)}</summary
								>
								<ul>
									{#each statement.callers as c (c.caller.extension_id + '/' + c.caller.device_id)}
										<li>
											<a href={link(`/admin/people/extensions/${encodeURIComponent(c.caller.extension_id)}`)}
												>{c.text}</a
											>
										</li>
									{/each}
								</ul>
								{#if moreCallers > 0}
									<p class="more">{t('lines.emergency_callers_more', { count: String(moreCallers) })}</p>
								{/if}
							</details>
						</li>
					{/if}
					{@render sites()}
				</ul>
			{/if}
		{/if}
		{#if (siteRows.length || siteCallers.length) && !routesShown}
			<ul class="routes">
				{@render sites()}
			</ul>
		{/if}
	</section>

	<section class="section" aria-labelledby="emergency-server-title">
		<h2 id="emergency-server-title">{t('callrules.emergency_server_title')}</h2>
		<p class="note">{t('callrules.emergency_note')}</p>
		<Facts
			label={t('callrules.emergency_server_title')}
			items={[
				{ label: t('callrules.emergency_numbers'), value: numbersValue },
				{ label: t('callrules.country'), value: regionName(emergency.country) }
			]}
		/>
		<form id={server.id} onsubmit={server.onsubmit} novalidate class="server-form">
			<Field label={t('callrules.emergency_trunk')} hint={t('callrules.emergency_trunk_hint')} width="host">
				{#snippet children(f)}<Select
						{...f}
						disabled={!canServer}
						options={trunkOptions}
						bind:value={server.values.trunk_id}
					/>{/snippet}
			</Field>
			<Field
				label={t('callrules.emergency_caller_id')}
				hint={t('callrules.emergency_caller_id_hint')}
				error={server.errors.caller_id}
				width="medium"
			>
				{#snippet children(f)}<Input
						{...f}
						readonly={!canServer}
						inputmode="tel"
						placeholder="+49 30 23125000"
						bind:value={server.values.caller_id}
					/>{/snippet}
			</Field>
			<Field
				label={t('callrules.emergency_ring')}
				hint={t('callrules.emergency_ring_hint')}
				error={server.errors.ring_seconds}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						readonly={!canServer}
						inputmode="numeric"
						placeholder="30"
						bind:value={server.values.ring_seconds}
					/>{/snippet}
			</Field>
			{#if canServer}
				<div class="save">
					<Button type="submit" variant="primary" busy={server.busy} disabled={!server.dirty}
						>{t('callrules.save')}</Button
					>
					<FormStatus status={server.status} />
				</div>
			{/if}
		</form>
	</section>

	{#if canServer}
		<EmergencyPlaces {emergency} {trunks} />
	{/if}

	{#if departments.length}
		<section class="section" aria-labelledby="emergency-dept-title">
			<h2 id="emergency-dept-title">{t('callrules.emergency_dept_title')}</h2>
			<p class="note">{t('callrules.emergency_dept_note')}</p>
			<Table
				{rows}
				{columns}
				key={(r) => r.department.id}
				label={t('callrules.emergency_dept_title')}
				emptyText={t('callrules.emergency_dept_empty')}
			/>
		</section>
	{/if}

	<section class="section" aria-labelledby="emergency-try-title">
		<h2 id="emergency-try-title">{t('callrules.try_emergency_title')}</h2>
		<p class="note">{t('callrules.try_emergency_note')}</p>
		<TryNumber emergency number={emergency.numbers.at(-1) ?? ''} />
	</section>
{/if}

{#if editing}
	<Dialog title={t('callrules.emergency_dept_edit', { name: editing.name })} onclose={() => (editing = null)}>
		<form id={dept.id} onsubmit={dept.onsubmit} novalidate>
			<Field label={t('callrules.emergency_trunk')} hint={t('callrules.emergency_dept_trunk_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: '', label: t('callrules.emergency_server_value') },
							...trunks.map((x) => ({ value: x.id, label: x.name }))
						]}
						bind:value={dept.values.trunk_id}
					/>{/snippet}
			</Field>
			<Field label={t('callrules.emergency_caller_id')} error={dept.errors.caller_id}>
				{#snippet children(f)}<Input
						{...f}
						inputmode="tel"
						placeholder={t('callrules.emergency_server_value')}
						bind:value={dept.values.caller_id}
					/>{/snippet}
			</Field>
			<FormStatus message={dept.status.state === 'error' ? dept.status.message : ''} tone="error" />
		</form>
		{#snippet footer()}
			<Button onclick={() => (editing = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={dept.id} busy={dept.busy}>{t('callrules.save')}</Button>
		{/snippet}
	</Dialog>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.statement {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		font-size: var(--text-md, 15px);
	}
	.routes {
		margin: 0 0 var(--space-3);
		padding: 0;
		list-style: none;
		max-width: var(--measure);
		border-top: 1px solid var(--rule);
	}
	.routes > li {
		padding-block: var(--space-3);
		border-bottom: 1px solid var(--rule);
	}
	.routes p {
		margin: 0;
	}
	.routes .site-off {
		color: var(--warning);
	}
	.routes .off {
		margin-block-start: var(--space-1);
		color: var(--warning);
		font-size: var(--text-sm);
	}
	.callers summary {
		cursor: pointer;
	}
	.callers ul {
		margin: var(--space-2) 0 0;
		padding-inline-start: var(--space-5);
	}
	.callers li + li {
		margin-block-start: var(--space-1);
	}
	.more {
		margin-block-start: var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.server-form {
		margin-block-start: var(--space-4);
	}
	.save {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
