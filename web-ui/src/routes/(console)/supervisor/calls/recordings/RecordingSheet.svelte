<!--
  One recording: who talked, when and how long, how it was made and how
  long it is kept, the player, the download and, with recording.delete,
  the delete (confirmed first). Playing from the start and downloading
  write an audit entry on the server. Under the facts, the transcript and
  the summary (lib/speech/TranscriptPanel), for a recording with audio.
-->
<script lang="ts">
	import { downloadHref, getRecording, type Recording } from '#lib/api/recordings.ts';
	import { formatBytes, formatClock, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { askAndDelete } from '#lib/recordings/delete.ts';
	import CutText from '#lib/recordings/CutText.svelte';
	import MissingSides from '#lib/recordings/MissingSides.svelte';
	import Player from '#lib/recordings/Player.svelte';
	import TranscriptPanel from '#lib/speech/TranscriptPanel.svelte';
	import {
		directionKey,
		errorKey,
		STATE_KEY,
		fileName,
		partyText,
		toText,
		playable,
		stateTone
	} from '#lib/recordings/recordings.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		recording: Recording;
		/** Who started an on-demand recording, as the list knows the extensions */
		extensionName: (id: string) => string;
		canDelete: boolean;
		onclose: () => void;
		/** It was deleted, or a deletion failed */
		onchanged: () => void;
	}

	let { recording: opened, extensionName, canDelete, onclose, onchanged }: Props = $props();

	let recording = $derived(opened);

	let deleting = $state(false);
	let status = $state('');

	const r = $derived(recording);
	const title = $derived(
		t('recordings.sheet_title', {
			from: partyText(r.from),
			to: toText(r, t('callrules.kind_conference_room'))
		})
	);

	const facts = $derived<Fact[]>([
		{ label: t('recordings.fact_state'), value: stateCell },
		{ label: t('recordings.fact_started'), value: startedCell },
		{ label: t('recordings.fact_duration'), value: formatClock(r.duration_ms / 1000) },
		...(r.cut ? [{ label: t('recordings.fact_cut'), value: cutCell }] : []),
		...(r.missing_sides.length ? [{ label: t('recordings.fact_missing'), value: missingCell }] : []),
		{ label: t('recordings.fact_direction'), value: t(directionKey(r.direction)) },
		{
			label: t('recordings.fact_reason'),
			value:
				r.reason === 'rule'
					? t('recordings.reason_rule')
					: r.reason === 'call_flow'
						? r.consent_numbers?.length
							? t('recordings.reason_call_flow_yes', { numbers: formatWords(r.consent_numbers) })
							: t('recordings.reason_call_flow')
						: r.reason === 'recovered'
							? t('recordings.reason_recovered')
							: r.reason === 'call_flow_message'
								? t('recordings.reason_call_flow_message')
								: t('recordings.reason_on_demand', {
										name: r.started_by_extension_id
											? extensionName(r.started_by_extension_id)
											: t('recordings.someone')
									})
		},
		// A file with one side only is neither
		...(r.stereo || !r.missing_sides.length
			? [
					{
						label: t('recordings.fact_channels'),
						value: r.stereo ? t('recordings.stereo') : t('recordings.mixed')
					}
				]
			: []),
		{ label: t('recordings.fact_size'), value: r.size_bytes ? formatBytes(r.size_bytes) : '' },
		{ label: t('recordings.fact_encrypted'), value: r.encrypted ? t('recordings.yes') : t('recordings.no') },
		{ label: t('recordings.fact_kept'), value: keptCell },
		...(r.delete_failed_at ? [{ label: t('recordings.state_not_deleted'), value: notDeletedCell }] : []),
		{
			label: t('recordings.fact_location'),
			value: t(
				r.location === 'archive'
					? 'recordings.location_archive'
					: r.location === 'both'
						? 'recordings.location_both'
						: 'recordings.location_local'
			)
		}
	]);

	async function remove() {
		status = '';
		try {
			const done = await askAndDelete(r.id, (on) => (deleting = on));
			if (done === 'cancelled') return;
			onchanged();
			if (done === 'deleted') onclose();
			else recording = await getRecording(r.id);
		} catch (err) {
			status = err instanceof Error && err.message ? err.message : t('recordings.action_failed');
			onchanged();
		}
	}
</script>

{#snippet stateCell()}<Status
		tone={stateTone(r.state)}
		label={t(STATE_KEY[r.state])}
		title={r.error ? t(errorKey(r.error)) : undefined}
	/>{/snippet}
{#snippet startedCell()}<Time value={r.started_at} kind="dateTime" seconds />{/snippet}
{#snippet cutCell()}{#if r.cut}<CutText cut={r.cut} />{/if}{/snippet}
{#snippet missingCell()}<MissingSides recording={r} />{/snippet}
{#snippet keptCell()}{#if r.keep_until}{t('recordings.kept_until')}
		<Time value={r.keep_until} kind="date" />{:else}{t('recordings.kept_always')}{/if}{/snippet}
{#snippet notDeletedCell()}<Time value={r.delete_failed_at} kind="dateTime" /><span
		>{t('recordings.not_deleted_retry')}</span
	>{/snippet}

<Sheet
	class="recording-sheet"
	{title}
	status={status || undefined}
	statusTone={status ? 'error' : 'neutral'}
	beforeclose={() => !deleting}
	{onclose}
>
	{#if playable(r)}
		<section class="section" aria-label={t('recordings.player_title')}>
			<Player recording={r} />
		</section>
	{:else}
		<p class="not-playable">{t('recordings.not_playable')}</p>
	{/if}
	<Facts items={facts} label={t('recordings.facts_label')} />
	{#if playable(r)}
		<TranscriptPanel source="recording" id={r.id} />
	{/if}
	{#snippet footer()}
		{#if canDelete}
			<Button
				class="sheet-footer-start delete-recording"
				variant="danger-quiet"
				icon={ICONS.delete}
				busy={deleting}
				onclick={() => void remove()}>{t('recordings.delete_ask')}</Button
			>
		{/if}
		<Button onclick={onclose}>{t('common.close')}</Button>
		{#if playable(r)}
			<Button
				class="download-recording"
				variant="primary"
				icon={ICONS.download}
				href={downloadHref(r.id)}
				download={fileName(r)}>{t('recordings.download')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.not-playable {
		margin: 0 0 var(--space-4);
		color: var(--text-muted);
	}
	.section {
		margin-block-end: var(--space-4);
	}
</style>
