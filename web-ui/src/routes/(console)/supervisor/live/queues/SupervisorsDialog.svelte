<!--
  A queue's supervisors (queue.edit): extensions that see the queue's live
  monitor and wallboards, log its agents in and out and listen to its
  calls (PUT /api/queues/{id}/supervisors). A search narrows the list.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { allExtensions } from '#lib/api/ringgroups.ts';
	import { listQueueSupervisors, setQueueSupervisors } from '#lib/api/supervisor.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import type { FormStatus as Status } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		queueId: string;
		queueName: string;
		onclose: () => void;
	}

	let { queueId, queueName, onclose }: Props = $props();

	let extensions = $state.raw<{ id: string; number: string; name: string }[]>([]);
	let selected = $state<string[]>([]);
	let query = $state('');
	let loaded = $state(false);
	let busy = $state(false);
	let status = $state<Status>({ state: 'idle', message: '' });

	async function load() {
		try {
			const [list, current] = await Promise.all([allExtensions(), listQueueSupervisors(queueId)]);
			extensions = list;
			selected = current.map((s) => s.extension_id);
			loaded = true;
		} catch (err) {
			status = {
				state: 'error',
				message: err instanceof Error && err.message ? err.message : t('queue_monitor.action_failed')
			};
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const choices = $derived.by(() => {
		const q = query.trim().toLowerCase();
		return extensions
			.filter(
				(x) => !q || selected.includes(x.id) || x.name.toLowerCase().includes(q) || x.number.includes(q)
			)
			.map((x) => ({
				value: x.id,
				title: x.name,
				description: t('queues.number_line', { number: x.number })
			}));
	});

	async function save() {
		busy = true;
		try {
			await setQueueSupervisors(queueId, selected);
			toast.success(t('queue_monitor.supervisors_saved', { name: queueName }));
			onclose();
		} catch (err) {
			status = {
				state: 'error',
				message: err instanceof Error && err.message ? err.message : t('queue_monitor.action_failed')
			};
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	class="supervisors-dialog"
	title={t('queue_monitor.supervisors_title', { name: queueName })}
	beforeclose={() => !busy}
	{onclose}
>
	<div class="sup-body">
		<p>{t('queue_monitor.supervisors_explain')}</p>
		<SearchField label={t('queue_monitor.supervisors_search')} bind:value={query} small />
		{#if loaded}
			{#if choices.length}
				<ChoiceList
					class="sup-list"
					type="checkbox"
					label={t('queue_monitor.supervisors')}
					{choices}
					bind:selected
				/>
			{:else}
				<p class="sup-none">{t('queue_monitor.supervisors_none')}</p>
			{/if}
		{:else if status.state !== 'error'}
			<p role="status">{t('queue_monitor.loading')}</p>
		{/if}
		<FormStatus {status} />
	</div>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button class="act-save" variant="primary" {busy} disabled={!loaded} onclick={() => void save()}
			>{t('queue_monitor.supervisors_save')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.sup-body {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.sup-body p {
		margin: 0;
	}
	.sup-none {
		color: var(--text-muted);
	}
</style>
