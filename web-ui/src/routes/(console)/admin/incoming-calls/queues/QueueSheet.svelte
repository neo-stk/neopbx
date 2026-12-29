<!--
  Add a queue or change one (queue.edit): name and number; the strategy
  with its skill escalation and the ring, wrap-up and priority times; the
  agents in hunting order with skill level and login; how long and how many
  callers may wait, the SLA time and the counters' reset; the prompts
  callers hear; the callback; and where callers go when the queue does not
  take or keep them. The server checks every value again.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		ESCALATIONS,
		RESETS,
		STRATEGIES,
		allQueues,
		createQueue,
		getQueue,
		updateQueue,
		type Queue
	} from '#lib/api/queues.ts';
	import { allExtensions, type ExtensionChoice } from '#lib/api/ringgroups.ts';
	import { allSchedules, type Schedule } from '#lib/api/schedules.ts';
	import { showNameOptions } from '#lib/callrules/show-name.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import PromptSetField from '#lib/prompts/PromptSetField.svelte';
	import { loadPrompts, type Prompt } from '#lib/callflows/names.ts';
	import PromptOrder from '#lib/media/PromptOrder.svelte';
	import { queuePromptChoices } from '#lib/media/prompts.ts';
	import {
		ESCALATION_KEY,
		RESET_KEY,
		STRATEGY_KEY,
		SUPERVISOR_MAILS,
		SUPERVISOR_MAIL_KEY,
		bodyFrom,
		changesFrom,
		formFrom,
		formProblems,
		moveAgent,
		splitList,
		usesSkills,
		withLogins,
		type QueueForm
	} from '#lib/queues/queues.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import RecordingTranscriptsField from '#lib/speech/RecordingTranscriptsField.svelte';
	import { can, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import MusicClassPicker from '#lib/media/MusicClassPicker.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Skeleton from '#lib/ui/Skeleton.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { saveOnTop } from '#lib/util/edits.ts';

	interface Props {
		/** null adds one */
		id: string | null;
		onclose: () => void;
		onsaved: (q: Queue) => void;
	}

	let { id, onclose, onsaved }: Props = $props();

	const adding = untrack(() => id === null);

	let queue = $state.raw<Queue | null>(null);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let others = $state.raw<{ id: string; number: string; name: string }[]>([]);
	let schedules = $state.raw<Schedule[]>([]);
	/** A new queue goes where the person may add one */
	let departments = $state.raw<Department[]>([]);
	const mine = $derived(startDepartments('queue.edit', departments).list);
	let picked = $state('');
	const department = $derived(picked || mine[0]?.id || '');
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let adding_ext = $state('');
	/** The catalogue's prompts for the pickers; null shows the text boxes (no prompt.view, or they did not load) */
	let prompts = $state.raw<Prompt[] | null>(null);
	$effect(() => {
		if (!can('prompt.view')) return;
		const ctrl = new AbortController();
		loadPrompts(i18n.lang || 'en', ctrl.signal).then(
			(list) => (prompts = list),
			() => undefined
		);
		return () => ctrl.abort();
	});

	const form = createForm({
		initial: formFrom(null),
		validate: (v) => {
			const p = formProblems(v);
			const out: Record<string, string> = {};
			for (const [k, key] of Object.entries(p)) out[k] = t(key);
			return out;
		},
		submit: async (v) => {
			let saved: Queue;
			try {
				saved = queue
					? await change(queue, v)
					: await withStepUp(() =>
							createQueue({ ...bodyFrom(v), ...(department ? { department_id: department } : {}) })
						);
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			toast.success(t(adding ? 'queues.added_done' : 'queues.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});

	async function change(on: Queue, mine: QueueForm): Promise<Queue> {
		const result = await saveOnTop({
			record: on,
			mine,
			valuesOf: formFrom,
			settle: withLogins,
			send: (f, q) => withStepUp(() => updateQueue(q.id, changesFrom(q, f), q.updated_at)),
			read: () => getQueue(on.id)
		});
		if ('saved' in result) return result.saved;
		queue = result.fresh;
		form.reset(formFrom(queue));
		form.values = result.values;
		throw new FormError(t('errors.changed_meanwhile'));
	}

	async function load() {
		loading = true;
		try {
			const [q, ext, qs, sc, depts] = await Promise.all([
				id ? getQueue(id) : Promise.resolve(null),
				allExtensions().catch(() => [] as ExtensionChoice[]),
				allQueues(),
				can('officehours.view') ? allSchedules().catch(() => [] as Schedule[]) : [],
				adding && can('department.view') ? allDepartments().catch(() => [] as Department[]) : []
			]);
			queue = q;
			schedules = sc;
			departments = depts;
			extensions = ext;
			others = qs.filter((x) => x.id !== id).map((x) => ({ id: x.id, number: x.number, name: x.name }));
			form.reset(formFrom(q));
			loadError = null;
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('queues.load_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	const strategyOptions = $derived(STRATEGIES.map((s) => ({ value: s, label: t(STRATEGY_KEY[s]) })));
	const escalationOptions = $derived(
		ESCALATIONS.map((s) => ({ value: s, label: t(ESCALATION_KEY[s] ?? s) }))
	);
	const resetOptions = $derived(RESETS.map((s) => ({ value: s, label: t(RESET_KEY[s] ?? s) })));
	const skillOptions = $derived([1, 2, 3, 4, 5].map((n) => ({ value: n, label: formatNumber(n) })));
	const callbackOptions = $derived([
		{ value: 'off' as const, label: t('queues.callback_off') },
		{ value: 'offer' as const, label: t('queues.callback_offer') }
	]);
	const languageOptions = $derived([
		{ value: '', label: t('queues.language_default') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);
	const scheduleOptions = $derived([
		{ value: '', label: t('queues.schedule_none') },
		...schedules.map((s) => ({ value: s.id, label: s.name }))
	]);
	const destinationOptions = $derived([
		{ value: '', label: t('queues.destination_none') },
		...extensions.map((x) => ({
			value: `extension:${x.id}`,
			label: t('queues.destination_extension', { number: x.number, name: x.name })
		})),
		...others.map((x) => ({
			value: `queue:${x.id}`,
			label: t('queues.destination_queue', { number: x.number, name: x.name })
		}))
	]);
	const addable = $derived(
		extensions
			.filter((x) => !form.values.agents.some((a) => a.extension_id === x.id))
			.map((x) => ({
				value: x.id,
				label: t('queues.destination_extension', { number: x.number, name: x.name })
			}))
	);

	function addAgent() {
		const x = extensions.find((e) => e.id === adding_ext);
		if (!x) return;
		form.values.agents = [
			...form.values.agents,
			{ extension_id: x.id, number: x.number, name: x.name, skill: 1, logged_in: true }
		];
		adding_ext = '';
	}

	function setAgent(index: number, patch: { skill?: number; logged_in?: boolean }) {
		form.values.agents = form.values.agents.map((a, i) => (i === index ? { ...a, ...patch } : a));
	}

	function removeAgent(index: number) {
		form.values.agents = form.values.agents.filter((_, i) => i !== index);
	}
</script>

<Sheet
	class="queue-sheet"
	wide
	title={adding ? t('queues.add_title') : t('queues.edit_title', { name: queue?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if loading}
		<p class="note" role="status">{t('queues.loading')}</p>
		<Skeleton lines={6} />
	{:else if loadError}
		<Notice tone="danger" role="alert" message={loadError} />
		<Button onclick={() => void load()}>{t('errors.try_again')}</Button>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<div class="row">
				<Field label={t('queues.name')} error={form.errors.name} required>
					{#snippet children(f)}<Input
							{...f}
							data-autofocus
							maxlength={80}
							bind:value={form.values.name}
						/>{/snippet}
				</Field>
				<Field label={t('queues.number')} error={form.errors.number} width="short" required>
					{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.values.number} />{/snippet}
				</Field>
			</div>
			{#if mine.length > 1}
				<Field label={t('ring_groups.field_department')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="queue-department"
							options={mine.map((d) => ({ value: d.id, label: d.name }))}
							bind:value={() => department, (id) => (picked = id)}
						/>{/snippet}
				</Field>
			{/if}

			<FormSection title={t('queues.section_strategy')}>
				<Field label={t('queues.strategy')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={strategyOptions}
							bind:value={form.values.strategy}
						/>{/snippet}
				</Field>
				{#if usesSkills(form.values.strategy)}
					<div class="row">
						<Field label={t('queues.escalation')} width="medium">
							{#snippet children(f)}<Select
									{...f}
									options={escalationOptions}
									bind:value={form.values.escalation}
								/>{/snippet}
						</Field>
						{#if form.values.escalation !== 'availability'}
							<Field label={t('queues.escalation_seconds')} width="short">
								{#snippet children(f)}<Input
										{...f}
										type="number"
										min={5}
										max={3600}
										bind:value={form.values.escalation_seconds}
									/>{/snippet}
							</Field>
						{/if}
					</div>
				{/if}
				<div class="row">
					<Field label={t('queues.ring_seconds')} error={form.errors.ring_seconds} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={5}
								max={600}
								bind:value={form.values.ring_seconds}
							/>{/snippet}
					</Field>
					<Field label={t('queues.wrap_up_seconds')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={3600}
								bind:value={form.values.wrap_up_seconds}
							/>{/snippet}
					</Field>
					<Field label={t('queues.priority')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={100}
								bind:value={form.values.priority}
							/>{/snippet}
					</Field>
				</div>
			</FormSection>

			<FormSection title={t('queues.section_agents')}>
				{#if form.values.agents.length}
					<ol class="agents" aria-label={t('queues.section_agents')}>
						{#each form.values.agents as agent, i (agent.extension_id)}
							<li class="agent">
								<span class="agent-name"
									>{agent.name}<span class="agent-number"
										>{t('queues.number_line', { number: agent.number })}</span
									></span
								>
								<label class="skill">
									<span class="skill-label">{t('queues.skill')}</span>
									<Select
										small
										options={skillOptions}
										value={agent.skill}
										onchange={(e) => setAgent(i, { skill: Number(e.currentTarget.value) })}
										aria-label={t('queues.skill_of', { name: agent.name })}
									/>
								</label>
								<Checkbox
									inline
									label={t('queues.logged_in')}
									checked={agent.logged_in}
									onchange={(e) => setAgent(i, { logged_in: e.currentTarget.checked })}
								/>
								<span class="agent-actions">
									<IconButton
										icon="expand_less"
										label={t('queues.move_up', { name: agent.name })}
										disabled={i === 0}
										onclick={() => (form.values.agents = moveAgent(form.values.agents, i, -1))}
									/>
									<IconButton
										icon="expand_more"
										label={t('queues.move_down', { name: agent.name })}
										disabled={i === form.values.agents.length - 1}
										onclick={() => (form.values.agents = moveAgent(form.values.agents, i, 1))}
									/>
									<IconButton
										icon="close"
										label={t('queues.remove_agent', { name: agent.name })}
										onclick={() => removeAgent(i)}
									/>
								</span>
							</li>
						{/each}
					</ol>
				{:else}
					<p class="note">{t('queues.no_agents_yet')}</p>
				{/if}
				<div class="row add-agent">
					<Field label={t('queues.add_agent')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								options={[{ value: '', label: t('queues.choose_extension') }, ...addable]}
								bind:value={adding_ext}
							/>{/snippet}
					</Field>
					<Button class="add-agent-button" icon={ICONS.add} disabled={!adding_ext} onclick={addAgent}
						>{t('queues.add_agent_button')}</Button
					>
				</div>
				<p class="note">{t('queues.agents_note')}</p>
				<Checkbox
					label={t('queues.ring_mobiles')}
					hint={t('queues.ring_mobiles_hint')}
					bind:checked={form.values.ring_mobiles}
				/>
				<Field label={t('numbers.show_name')} hint={t('numbers.show_name_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={showNameOptions(t)}
							bind:value={form.values.show_name}
						/>{/snippet}
				</Field>
				<Field label={t('queues.schedule')} hint={t('queues.schedule_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={scheduleOptions}
							bind:value={form.values.schedule_id}
						/>{/snippet}
				</Field>
			</FormSection>

			<FormSection title={t('queues.section_chats')}>
				<Field
					label={t('queues.chat_limit')}
					hint={t('queues.zero_no_limit')}
					error={form.errors.chat_limit}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							type="number"
							min={0}
							max={100}
							bind:value={form.values.chat_limit}
						/>{/snippet}
				</Field>
				<Checkbox
					label={t('queues.chat_during_calls')}
					hint={t('queues.chat_during_calls_hint')}
					bind:checked={form.values.chat_during_calls}
				/>
			</FormSection>

			<FormSection title={t('queues.section_waiting')}>
				<div class="row">
					<Field label={t('queues.max_wait_seconds')} hint={t('queues.zero_no_limit')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={86400}
								bind:value={form.values.max_wait_seconds}
							/>{/snippet}
					</Field>
					<Field label={t('queues.max_callers')} hint={t('queues.zero_no_limit')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={1000}
								bind:value={form.values.max_callers}
							/>{/snippet}
					</Field>
					<Field label={t('queues.sla_seconds')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={3600}
								bind:value={form.values.sla_seconds}
							/>{/snippet}
					</Field>
				</div>
				<div class="row">
					<Field label={t('queues.missed_calls_logout')} width="short">
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={0}
								max={20}
								bind:value={form.values.missed_calls_logout}
							/>{/snippet}
					</Field>
					<Field label={t('queues.stats_reset')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								options={resetOptions}
								bind:value={form.values.stats_reset}
							/>{/snippet}
					</Field>
				</div>
				<Field label={t('queues.priority_callers')} hint={t('queues.priority_callers_hint')}>
					{#snippet children(f)}<Input {...f} bind:value={form.values.priority_callers} />{/snippet}
				</Field>
				<RecordingTranscriptsField
					bind:value={form.values.recording_transcripts}
					saved={queue?.recording_transcripts ?? null}
				/>
			</FormSection>

			<FormSection title={t('queues.section_announcements')}>
				<div class="row">
					<Field label={t('queues.music_class')} width="medium">
						{#snippet children(f)}<MusicClassPicker {...f} bind:value={form.values.music_class} />{/snippet}
					</Field>
					<Field label={t('queues.language')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								options={languageOptions}
								bind:value={form.values.language}
							/>{/snippet}
					</Field>
					<PromptSetField
						inherits
						department={queue?.department_id ?? ''}
						bind:value={form.values.prompt_set_id}
					/>
				</div>
				<Field
					label={t('queues.intro_prompt')}
					hint={prompts ? undefined : t('queues.prompt_hint')}
					width="medium"
				>
					{#snippet children(f)}
						{#if prompts}
							<Select
								{...f}
								options={[
									{ value: '', label: t('common.none') },
									...queuePromptChoices(prompts, [form.values.intro_prompt])
								]}
								bind:value={form.values.intro_prompt}
							/>
						{:else}
							<Input {...f} bind:value={form.values.intro_prompt} />
						{/if}
					{/snippet}
				</Field>
				<Checkbox label={t('queues.intro_full')} bind:checked={form.values.intro_full} />
				<Field
					label={t('queues.position_interval_seconds')}
					hint={t('queues.interval_hint')}
					error={form.errors.position_interval_seconds}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							type="number"
							min={0}
							max={3600}
							bind:value={form.values.position_interval_seconds}
						/>{/snippet}
				</Field>
				<Checkbox label={t('queues.announce_wait')} bind:checked={form.values.announce_wait} />
				<Field label={t('queues.comfort_prompts')} hint={prompts ? undefined : t('queues.comfort_hint')}>
					{#snippet children(f)}
						{#if prompts}
							<PromptOrder
								id={f.id}
								describedby={f.describedby}
								value={splitList(form.values.comfort_prompts)}
								choices={queuePromptChoices(prompts, splitList(form.values.comfort_prompts))}
								onchange={(next) => (form.values.comfort_prompts = next.join(', '))}
							/>
						{:else}
							<Input {...f} bind:value={form.values.comfort_prompts} />
						{/if}
					{/snippet}
				</Field>
				<Field
					label={t('queues.comfort_interval_seconds')}
					hint={t('queues.interval_hint')}
					error={form.errors.comfort_interval_seconds}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							type="number"
							min={0}
							max={3600}
							bind:value={form.values.comfort_interval_seconds}
						/>{/snippet}
				</Field>
				<Checkbox label={t('queues.comfort_random')} bind:checked={form.values.comfort_random} />
			</FormSection>

			<FormSection title={t('queues.section_callback')}>
				<Field label={t('queues.callback')} hint={t('queues.callback_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={callbackOptions}
							bind:value={form.values.callback}
						/>{/snippet}
				</Field>
				{#if form.values.callback === 'offer'}
					<div class="row">
						<Field label={t('queues.callback_after_seconds')} width="short">
							{#snippet children(f)}<Input
									{...f}
									type="number"
									min={0}
									max={3600}
									bind:value={form.values.callback_after_seconds}
								/>{/snippet}
						</Field>
						<Field label={t('queues.callback_key')} error={form.errors.callback_key} width="short">
							{#snippet children(f)}<Input
									{...f}
									maxlength={1}
									bind:value={form.values.callback_key}
								/>{/snippet}
						</Field>
					</div>
				{/if}
				<Checkbox label={t('queues.callback_on_timeout')} bind:checked={form.values.callback_on_timeout} />
				<Field label={t('queues.callback_prefix')} hint={t('queues.callback_prefix_hint')} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							maxlength={4}
							bind:value={form.values.callback_prefix}
						/>{/snippet}
				</Field>
			</FormSection>

			<FormSection title={t('queues.section_destinations')}>
				<Field label={t('queues.timeout_destination')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={destinationOptions}
							bind:value={form.values.timeout_destination}
						/>{/snippet}
				</Field>
				<Field label={t('queues.full_destination')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={destinationOptions}
							bind:value={form.values.full_destination}
						/>{/snippet}
				</Field>
				<Field label={t('queues.no_agents_destination')} hint={t('queues.no_agents_hint')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={destinationOptions}
							bind:value={form.values.no_agents_destination}
						/>{/snippet}
				</Field>
				<Checkbox label={t('queues.leave_prompts')} bind:checked={form.values.leave_prompts} />
				<fieldset class="mails">
					<legend>{t('queues.mails_title')}</legend>
					{#each SUPERVISOR_MAILS as kind (kind)}
						<Checkbox
							label={t(SUPERVISOR_MAIL_KEY[kind])}
							checked={form.values.supervisor_mails.includes(kind)}
							onchange={(e) =>
								(form.values.supervisor_mails = e.currentTarget.checked
									? [...form.values.supervisor_mails, kind]
									: form.values.supervisor_mails.filter((k) => k !== kind))}
						/>
					{/each}
					<p class="note">{t('queues.mails_hint')}</p>
				</fieldset>
				<Field label={t('queues.followup_days')} hint={t('queues.followup_days_hint')} width="short">
					{#snippet children(f)}<Input
							{...f}
							type="number"
							min={0}
							max={365}
							bind:value={form.values.followup_days}
						/>{/snippet}
				</Field>
			</FormSection>
		</form>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={loading || !!loadError}
			>{adding ? t('queues.add') : t('queues.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.mails {
		min-width: 0;
		margin: var(--space-3) 0 0;
		padding: 0;
		border: 0;
	}
	.mails legend {
		margin-bottom: var(--space-1);
		padding: 0;
		font-weight: var(--strong);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
		align-items: flex-start;
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.agents {
		margin: 0 0 var(--space-3);
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--border);
	}
	.agent {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-4);
		align-items: center;
		padding: var(--space-2) 0;
		border-bottom: 1px solid var(--border);
	}
	.agent-name {
		flex: 1 1 12rem;
		min-width: 0;
	}
	.agent-number {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.skill {
		display: inline-flex;
		gap: var(--space-2);
		align-items: center;
	}
	.skill-label {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.agent-actions {
		display: inline-flex;
		gap: var(--space-1);
		margin-inline-start: auto;
	}
	.add-agent {
		align-items: flex-end;
	}
	.add-agent :global(.add-agent-button) {
		margin-bottom: var(--space-4);
	}
</style>
