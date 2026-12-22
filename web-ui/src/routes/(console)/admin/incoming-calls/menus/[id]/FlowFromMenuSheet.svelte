<!--
  Turn a voice menu into a call flow (#956): the flow's number, and
  whether the numbers that send calls to the menu move to it. The sheet
  first asks the server what the flow would leave out and says it; then
  moving the numbers starts unticked (P100, #1387). The server makes the
  flow, publishes it when it checks clean; the designer opens next. The
  menu stays.
-->
<script lang="ts" module>
	/** The words of what a flow made from a menu leaves out (callflows.Left*) */
	export const LEFT_KEY: Readonly<Record<string, string>> = {
		recording: 'ivr.left_recording',
		direct_dial: 'ivr.left_direct_dial',
		language_rule: 'ivr.left_language_rule',
		greeting: 'ivr.left_greeting',
		by_name: 'ivr.left_by_name',
		prompt_set: 'ivr.left_prompt_set',
		back: 'ivr.left_back'
	};
</script>

<script lang="ts">
	import { flowFromMenu, type FromMenu } from '#lib/api/callflows.ts';
	import { freeNumbers, type IVRMenu } from '#lib/api/ivr.ts';
	import { formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		menu: IVRMenu;
		onclose: () => void;
		ondone: (made: FromMenu) => void;
	}

	let { menu, onclose, ondone }: Props = $props();

	// What the flow leaves out, from a dry run; null until it answered
	let left = $state<string[] | null>(null);
	let previewFailed = $state(false);
	const mayMove = canWrite('number.edit');
	const form = createForm({
		initial: { number: '', move: false },
		validate: (v) => ({
			number: /^[1-9][0-9]{1,7}$/.test(v.number.trim()) ? undefined : t('callflows.number_invalid')
		}),
		submit: async (v) => {
			if (left === null) return;
			const made = await flowFromMenu({
				menu_id: menu.id,
				number: v.number.trim(),
				move_numbers: v.move,
				accept_left: v.move ? (left ?? []) : []
			});
			ondone(made);
		}
	});

	$effect(() => {
		flowFromMenu({ menu_id: menu.id, dry_run: true }).then(
			(made) => {
				left = made.left;
				// An exact copy moves the numbers unless the person says not to
				if (mayMove && made.left.length === 0) form.values.move = true;
			},
			() => (previewFailed = true)
		);
	});

	let suggestions = $state<string[]>([]);
	$effect(() => {
		const ctrl = new AbortController();
		freeNumbers(menu.department_id, ctrl.signal).then(
			(n) => (suggestions = n),
			() => (suggestions = [])
		);
		return () => ctrl.abort();
	});
</script>

<Sheet
	title={t('ivr.to_flow_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<p class="about">{t('ivr.to_flow_about', { name: menu.name })}</p>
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
					data-autofocus
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		{#if previewFailed}
			<p role="alert">{t('ivr.to_flow_preview_failed')}</p>
		{:else if left?.length}
			<p class="about">
				{t('ivr.to_flow_left', { list: formatWords(left.map((x) => t(LEFT_KEY[x] ?? x))) })}
			</p>
		{/if}
		{#if mayMove}<Checkbox
				label={t('ivr.to_flow_move')}
				hint={left?.length ? t('ivr.to_flow_move_left_hint') : t('ivr.to_flow_move_hint')}
				disabled={left === null}
				bind:checked={form.values.move}
			/>{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} disabled={left === null} busy={form.busy}
			>{t('ivr.to_flow')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.about {
		margin: 0 0 var(--space-4);
		max-width: var(--measure);
	}
</style>
