<!--
  Add a call flow (callflow.edit): its number from the number space (free
  numbers of the department are offered), its name, department and what
  it is for, and what it starts from: a short welcome, a ready-made flow,
  or a file exported from another flow (checked by the server first).
  Nothing is published yet; the designer opens next.
-->
<script lang="ts">
	import { departmentHours, withHours } from '#lib/callflows/officehours.ts';
	import { TEMPLATE_KEY } from '#lib/callflows/templates.ts';
	import { blankDocument } from '#lib/callflows/editor.svelte.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import {
		checkFlow,
		createFlow,
		listTemplates,
		type CallFlowDetail,
		type FlowDocument,
		type Template
	} from '#lib/api/callflows.ts';
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import { freeNumbers } from '#lib/api/ivr.ts';
	import { allSchedules } from '#lib/api/schedules.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { parseImport } from '#lib/callflows/model.ts';
	import { missing, withoutAttachments } from '#lib/callflows/restricted.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (f: CallFlowDetail) => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	let templates = $state.raw<Template[]>([]);
	$effect(() => {
		const ctrl = new AbortController();
		listTemplates(ctrl.signal).then(
			(list) => (templates = list),
			() => (templates = [])
		);
		return () => ctrl.abort();
	});

	const choices = $derived([
		...templates.flatMap((x) => {
			const keys = TEMPLATE_KEY[x.id];
			return keys ? [{ value: x.id, title: t(keys.title), description: t(keys.about) }] : [];
		}),
		{ value: 'blank', title: t('callflows.start_blank'), description: t('callflows.start_blank_about') },
		{ value: 'import', title: t('callflows.start_import'), description: t('callflows.start_import_about') }
	]);

	/** A new one goes where the person may add one */
	const mine = $derived(startDepartments('callflow.edit', departments));
	const departmentOptions = $derived([
		...(mine.start ? [] : [{ value: '', label: t('callflows.department_default') }]),
		...mine.list.map((d) => ({ value: d.id, label: d.name }))
	]);

	let files = $state<FileList | null>(null);
	let imported = $state.raw<FlowDocument | undefined>();
	let importError = $state('');

	async function readImport(file: File, departmentId: string, signal: AbortSignal): Promise<FlowDocument> {
		if (file.size > 512 * 1024) throw new FormError(t('callflows.import_too_large'));
		const doc = parseImport(await file.text());
		if (!doc) throw new FormError(t('callflows.import_invalid'));
		const result = await checkFlow(doc, { departmentId }, signal);
		const lacks = missing(result);
		if (lacks) throw new FormError(lacks);
		return doc;
	}

	/**
	 * A ready flow with the department's office hours where it checks
	 * office hours and names none: the department's main hours, else its
	 * only ones. Without one the step says to choose them.
	 */
	async function withOfficeHours(doc: FlowDocument, departmentId: string): Promise<FlowDocument> {
		const open = doc.nodes.some((n) => n.type === 'office_hours' && !n.config.schedule_id);
		if (!open || !can('officehours.view')) return doc;
		try {
			const dept = departmentId || departments.find((d) => d.is_default)?.id || '';
			return withHours(doc, departmentHours(await allSchedules(), dept));
		} catch {
			return doc;
		}
	}

	const form = createForm({
		initial: { number: '', name: '', department_id: '', description: '', start: 'closed_hours' },
		validate: (v) => ({
			number: /^[1-9][0-9]{1,7}$/.test(v.number.trim()) ? undefined : t('callflows.number_invalid'),
			name: v.name.trim() ? undefined : t('callflows.name_required')
		}),
		submit: async (v) => {
			const departmentId = v.department_id || mine.start;
			let document: FlowDocument | undefined;
			if (v.start === 'import') {
				if (!imported) return;
				document = imported;
			} else if (v.start === 'blank') document = blankDocument();
			const template = templates.find((x) => x.id === v.start);
			if (template && !document) {
				document = await withOfficeHours(template.document, departmentId);
				const lacks = await checkFlow(document, { departmentId });
				if (lacks.recording_permission_required_in) document = withoutAttachments(document);
			}
			const saved = await createFlow({
				number: v.number.trim(),
				name: v.name.trim(),
				description: v.description.trim(),
				department_id: departmentId || undefined,
				template: document ? undefined : v.start,
				document
			});
			toast.success(t('callflows.added_done', { name: saved.name, number: saved.number }));
			onsaved(saved);
			onclose();
		}
	});

	$effect(() => {
		imported = undefined;
		importError = '';
		if (form.values.start !== 'import' || !files?.[0]) return;
		const ctrl = new AbortController();
		readImport(files[0], form.values.department_id || mine.start, ctrl.signal).then(
			(document) => {
				if (!ctrl.signal.aborted) imported = document;
			},
			(error) => {
				if (!ctrl.signal.aborted)
					importError =
						error instanceof FormError || error instanceof ApiError
							? error.message
							: t('callflows.action_failed');
			}
		);
		return () => ctrl.abort();
	});

	let suggestions = $state<string[]>([]);
	$effect(() => {
		const dept = form.values.department_id || mine.start;
		const ctrl = new AbortController();
		freeNumbers(dept, ctrl.signal).then(
			(n) => (suggestions = n),
			() => (suggestions = [])
		);
		return () => ctrl.abort();
	});
</script>

<Sheet
	class="flow-sheet"
	title={t('callflows.add_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('callflows.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="flow-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if mine.list.length > 1}
			<Field label={t('callflows.department')} width="host">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={
							() => form.values.department_id || mine.start, (id) => (form.values.department_id = id)
						}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('callflows.number')}
			hint={suggestions.length
				? t('callflows.number_free', { numbers: formatWords(suggestions) })
				: t('callflows.number_hint')}
			error={form.errors.number}
			required
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="flow-number"
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<Field label={t('callflows.description_label')} hint={t('callflows.description_hint')}>
			{#snippet children(f)}<Textarea
					{...f}
					rows={2}
					maxlength={500}
					bind:value={form.values.description}
				/>{/snippet}
		</Field>
		<ChoiceList
			label={t('callflows.start_from')}
			{choices}
			bind:value={form.values.start}
			name="flow-start"
		/>
		{#if form.values.start === 'import'}
			<Field label={t('callflows.import_file')} hint={t('callflows.import_hint')} error={importError}>
				{#snippet children(f)}<FilePicker {...f} accept="application/json,.json" bind:files />{/snippet}
			</Field>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button
			variant="primary"
			type="submit"
			form={form.id}
			busy={form.busy}
			disabled={form.values.start === 'import' && !imported}>{t('callflows.add')}</Button
		>
	{/snippet}
</Sheet>
