<!--
  Call rules › Outbound (route.view): the outbound rules in the order the
  engine tries them, each with what it matches, what it does to the
  number and its trunks in order. With route.edit the order changes by
  dragging a row or with its move buttons, which keep the keyboard focus
  on the rule (PUT /api/outbound-rules/order; the server refuses an
  order made from an old list). Try a number shows what a number dialled
  from an extension would do.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		deleteOutboundRule,
		listOutboundRules,
		orderOutboundRules,
		type OutboundRule
	} from '#lib/api/callrules.ts';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import type { Bridge } from '#lib/api/bridges.ts';
	import type { Trunk } from '#lib/api/trunks.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import OutboundRuleSheet from './OutboundRuleSheet.svelte';
	import TryNumber from './TryNumber.svelte';
	import { ruleSentence } from '#lib/lines/lines.ts';
	import { moved, movesOnlyOwn, ruleChanges, ruleConditions, ruleRoutes } from './callrules.ts';

	interface Props {
		trunks: Trunk[];
		bridges: Bridge[];
		departments: Department[];
	}

	let { trunks, bridges, departments }: Props = $props();

	const canEdit = canWrite('route.edit');
	/** A system role: may change the server's rules and their order */
	const serverWide = canEdit && can('trunk.edit');

	let rules = $state.raw<OutboundRule[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	async function load() {
		loading = true;
		try {
			rules = await listOutboundRules();
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('callrules.list_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const routes = $derived(ruleRoutes(trunks, bridges));
	const trunkName = (id: string) => routes.find((x) => x.id === id)?.name ?? id;
	/* A line that is off says so in a rule's sentence: the engine skips it (#878) */
	const ruleLineName = (id: string) => {
		const line = routes.find((x) => x.id === id);
		return line && !line.enabled ? t('callrules.trunk_off_name', { name: line.name }) : trunkName(id);
	};
	const deptName = (id: string | null) =>
		id ? (departments.find((d) => d.id === id)?.name ?? id) : t('callrules.whole_server');
	/** The rest of what a rule matches and what it does to the number, besides its prefix */
	function ruleDetails(r: OutboundRule): string {
		const when = ruleConditions(r)
			.filter((c) => c.key !== 'callrules.cond_prefix')
			.map((c) => t(c.key, c.values));
		const what = ruleChanges(r).map((c) => t(c.key, c.values));
		return formatWords([...when, ...what]);
	}
	const movable = (r: OutboundRule) => canEdit && (serverWide || r.department_id !== null);
	/* A move shifts every rule between the two places; each of them must be one the person may change (#379) */
	const canMove = (from: number, to: number) => movesOnlyOwn(rules, from, to, movable);

	/* ── The order ── */

	let saving = $state(false);

	async function move(from: number, to: number) {
		if (saving || !canMove(from, to)) return;
		const before = rules;
		const rule = before[from];
		if (!rule) return;
		const next = moved(rules, from, to);
		const name = rule.name;
		rules = next;
		saving = true;
		try {
			rules = await orderOutboundRules(next.map((r) => r.id));
			line = { message: t('callrules.moved', { name, place: formatNumber(to + 1) }), tone: 'ok' };
			// The move button stays under the keyboard, on the rule in its new place
			const up = to < from;
			requestAnimationFrame(() => {
				const row = document.getElementById(`rule-${rule.id}`);
				const buttons = row?.querySelectorAll<HTMLButtonElement>('.acts button');
				const want = buttons?.[up ? 0 : 1];
				(want && !want.disabled ? want : buttons?.[up ? 1 : 0])?.focus();
			});
		} catch (err) {
			rules = before;
			line = {
				message: err instanceof Error && err.message ? err.message : t('callrules.move_failed'),
				tone: 'error'
			};
			if (err instanceof ApiError && err.code === 'rule_order_stale') void load();
		} finally {
			saving = false;
		}
	}

	let dragFrom = $state<number | null>(null);
	let dragOver = $state<number | null>(null);

	function drop(e: DragEvent, i: number) {
		e.preventDefault();
		const from = dragFrom;
		dragFrom = dragOver = null;
		if (from !== null) void move(from, i);
	}

	/* ── Rules ── */

	let editing = $state<{ rule: OutboundRule | null } | null>(null);

	async function remove(r: OutboundRule) {
		const ok = await confirm({
			title: t('callrules.delete_rule_title'),
			message: t('callrules.delete_rule_confirm', { name: r.name }),
			confirmLabel: t('callrules.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteOutboundRule(r.id);
			toast.success(t('callrules.rule_deleted', { name: r.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('callrules.action_failed'));
		}
	}

	const nextPosition = $derived(Math.min(10000, (rules.at(-1)?.position ?? 0) + 10));
</script>

<section class="section" aria-labelledby="outbound-title">
	<div class="section-head">
		<h2 id="outbound-title">{t('server.nav.outgoing_rules')}</h2>
		{#if canEdit && routes.length}
			<Button class="add-rule" variant="primary" icon={ICONS.add} onclick={() => (editing = { rule: null })}
				>{t('callrules.add_rule')}</Button
			>
		{/if}
	</div>
	<p class="note">{t('callrules.outbound_note')}</p>
	{#if canEdit && rules.length > 1}<p class="note">{t('callrules.order_note')}</p>{/if}

	{#if loading && !rules.length}
		<States kind="loading" message={t('callrules.loading')} />
	{:else if loadError}
		<States kind="error" message={loadError} onretry={() => void load()} />
	{:else if !rules.length}
		<States kind="empty" message={t('callrules.outbound_empty')} />
	{:else}
		<ol class="rules" aria-label={t('server.nav.outgoing_rules')} aria-busy={saving}>
			{#each rules as r, i (r.id)}
				<li
					id={`rule-${r.id}`}
					class="rule"
					class:over={dragOver === i && dragFrom !== i}
					class:dragging={dragFrom === i}
					draggable={movable(r)}
					aria-label={t('callrules.rule_aria', { place: formatNumber(i + 1), name: r.name })}
					ondragstart={(e) => {
						dragFrom = i;
						e.dataTransfer?.setData('text/plain', r.id);
					}}
					ondragover={(e) => {
						if (dragFrom === null || !canMove(dragFrom, i)) return;
						e.preventDefault();
						dragOver = i;
					}}
					ondragleave={() => {
						if (dragOver === i) dragOver = null;
					}}
					ondrop={(e) => drop(e, i)}
					ondragend={() => (dragFrom = dragOver = null)}
				>
					<span class="place" aria-hidden="true">{formatNumber(i + 1)}</span>
					<div class="body">
						<p class="sentence">{ruleSentence(r, ruleLineName, t)}</p>
						<p class="line">
							<span class="name">{r.name}</span>
							<span>{deptName(r.department_id)}</span>
							{#if ruleDetails(r)}<span>{ruleDetails(r)}</span>{/if}
						</p>
					</div>
					<div class="acts">
						{#if movable(r)}
							<IconButton
								icon="expand_less"
								label={t('callrules.move_up', { name: r.name })}
								disabled={!canMove(i, i - 1) || saving}
								onclick={() => void move(i, i - 1)}
							/>
							<IconButton
								icon="expand_more"
								label={t('callrules.move_down', { name: r.name })}
								disabled={!canMove(i, i + 1) || saving}
								onclick={() => void move(i, i + 1)}
							/>
						{/if}
						{#if canEdit && (serverWide || r.department_id !== null)}
							<MenuButton kebab label={t('callrules.actions_for', { name: r.name })}>
								<MenuItem icon={ICONS.edit} onselect={() => (editing = { rule: r })}
									>{t('callrules.edit')}</MenuItem
								>
								<MenuDivider />
								<MenuItem icon={ICONS.delete} danger onselect={() => void remove(r)}
									>{t('callrules.delete_menu')}</MenuItem
								>
							</MenuButton>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
		<FormStatus message={line.message} tone={line.tone} />
	{/if}
</section>

<section class="section" aria-labelledby="try-title">
	<h2 id="try-title">{t('callrules.try_title')}</h2>
	<p class="note">{t('callrules.try_note')}</p>
	<TryNumber {rules} />
</section>

{#if editing}
	<OutboundRuleSheet
		rule={editing.rule}
		{trunks}
		{routes}
		{departments}
		{serverWide}
		{nextPosition}
		onclose={() => (editing = null)}
		onsaved={() => void load()}
	/>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.rules {
		margin: 0 0 var(--space-2);
		padding: 0;
		list-style: none;
		border-block-start: 1px solid var(--rule);
	}
	.rule {
		display: flex;
		align-items: flex-start;
		gap: var(--space-3);
		padding: var(--space-2) var(--space-2);
		border-block-end: 1px solid var(--rule);
		background: var(--bg);
	}
	.rule[draggable='true'] {
		cursor: grab;
	}
	.rule.over {
		box-shadow: inset 0 2px 0 var(--accent);
	}
	.rule.dragging {
		opacity: 0.5;
	}
	.place {
		min-width: 2ch;
		padding-block-start: 2px;
		color: var(--text-muted);
		font-variant-numeric: tabular-nums;
		text-align: end;
	}
	.body {
		flex: 1;
		min-width: 0;
	}
	.sentence {
		margin: 0;
		font-weight: 600;
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-3);
		margin: var(--space-1) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.name {
		color: var(--text);
	}
	.acts {
		display: flex;
		align-items: center;
	}
	@media (pointer: coarse) {
		.rule {
			min-height: 44px;
		}
	}
</style>
