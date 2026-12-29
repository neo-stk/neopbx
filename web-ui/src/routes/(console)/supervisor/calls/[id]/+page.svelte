<!--
  Supervisor > Call detail (/supervisor/calls/[id]): one calm reading-width
  screen uniting the call's header & Call back action, chronological Call path,
  Recording player with download/delete, clickable synced Transcript & summary,
  Call quality strip, and collapsible technical details. Loads once; only
  while a transcript or a summary is being made it asks for that again.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { callFilters, getCall, type Call, type CallFilters } from '#lib/api/calls.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { audioHref, downloadHref, listRecordings, type Recording } from '#lib/api/recordings.ts';
	import { getTranscript, requestSummary, requestTranscript, type SpeechResult } from '#lib/api/speech.ts';
	import {
		DIRECTION_KEY,
		ENDED_BY_KEY,
		RESULT_KEY,
		ROLE_KEY,
		outcomeKey,
		seconds,
		textDir,
		word
	} from '#lib/calls/calllog.ts';
	import { qualityLine } from '#lib/calls/quality.ts';
	import {
		formatBytes,
		formatClock,
		formatDuration,
		formatMilliseconds,
		formatNumber,
		formatPercent,
		formatTime,
		languageName
	} from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { link } from '#lib/nav.ts';
	import { askAndDelete } from '#lib/recordings/delete.ts';
	import MissingSides from '#lib/recordings/MissingSides.svelte';
	import {
		errorKey,
		fileName,
		partyText,
		playable,
		stateTone,
		STATE_KEY
	} from '#lib/recordings/recordings.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import CallMood from '#lib/speech/CallMood.svelte';
	import { reasonKey, transcriptLines, transcriptState } from '#lib/speech/speech.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import {
		activeTranscriptIndex,
		buildCallPath,
		callBackNumber,
		callDurationSeconds,
		callHandlerLabel,
		callNameLookupFrom,
		callPrimaryParty,
		formatCallClock,
		formatCodecName,
		isMissedCall,
		primaryCallQuality
	} from '#lib/supervisor/calls-view.ts';
	import { QUALITY_REASON_KEY } from '#lib/softphone/labels.ts';
	import AudioPlayer from '#lib/media/AudioPlayer.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	import CallTrace from './CallTrace.svelte';

	const callId = $derived(page.params.id ?? '');
	const canSeeCalls = $derived(can('call.view'));
	const canDeleteRecording = $derived(canWrite('recording.delete'));

	let call = $state.raw<Call | null>(null);
	let filters = $state.raw<CallFilters | null>(null);
	let recordings = $state.raw<Recording[]>([]);
	let speech = $state.raw<SpeechResult | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let loadError = $state<string | null>(null);
	let generation = 0;
	/** Goes up when the transcript shown is another one or is made anew: an answer from before is dropped */
	let speechAsked = 0;

	/* ── Audio player state ── */
	let player = $state<ReturnType<typeof AudioPlayer> | null>(null);
	let playing = $state(false);
	let currentTime = $state(0);
	let audioFailed = $state(false);

	/* ── Transcript actions state ── */
	let speechBusy = $state<'' | 'transcript' | 'summary'>('');
	let speechStatus = $state('');
	let speechStatusTone = $state<'ok' | 'error'>('ok');
	let deletingRec = $state(false);

	async function loadSpeech(recordingId: string) {
		const asked = speechAsked;
		try {
			const result = await getTranscript('recording', recordingId);
			if (asked === speechAsked) speech = result;
		} catch {
			// Transcript is optional; audio still works
		}
	}

	async function loadAll(id: string) {
		const gen = ++generation;
		speechAsked++;
		loading = true;
		notFound = false;
		loadError = null;
		call = null;
		recordings = [];
		speech = null;
		playing = false;
		currentTime = 0;
		audioFailed = false;
		speechStatus = '';

		try {
			const [detail, f] = await Promise.all([getCall(id), callFilters().catch(() => null)]);
			if (gen !== generation) return;
			call = detail;
			filters = f;

			const hasRecSegment = (detail.segments ?? []).some((s) => Boolean(s.recording_id));
			if (detail.has_recording || hasRecSegment) {
				try {
					const recPage = await listRecordings({ call_id: detail.id, limit: 10, offset: 0 });
					if (gen !== generation) return;
					recordings = recPage.items;
					const ready = recPage.items.find((r) => playable(r));
					if (ready) await loadSpeech(ready.id);
				} catch {
					// Recording lookup is optional for callers without recording access
				}
			}
		} catch (err) {
			if (gen !== generation) return;
			if (err instanceof ApiError && err.status === 404) {
				notFound = true;
			} else {
				loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.detail_failed');
			}
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		const id = callId;
		if (!id) return;
		untrack(() => void loadAll(id));
	});

	/* ── Derived view models ── */

	const names = $derived(callNameLookupFrom(filters));
	const primary = $derived(call ? callPrimaryParty(call, t('calls.anonymous'), t('calls.help_line')) : null);
	const handler = $derived(call ? callHandlerLabel(call, names) : '');
	const missed = $derived(call ? isMissedCall(call) : false);
	const dialNumber = $derived(call ? callBackNumber(call) : '');
	const durationSec = $derived(call ? callDurationSeconds(call) : 0);
	const pathSteps = $derived(call ? buildCallPath(call, names, t) : []);
	const primaryRec = $derived(recordings.find((r) => playable(r)) ?? recordings[0] ?? null);
	const qualityStrip = $derived(call ? primaryCallQuality(call) : null);

	const tstate = $derived(speech ? transcriptState(speech.transcript_state) : 'none');
	const lines = $derived(
		speech ? transcriptLines(speech, (ch) => t('speech.speaker_channel', { channel: String(ch) })) : []
	);
	const activeLineIndex = $derived(activeTranscriptIndex(lines, currentTime));

	const madeBy = $derived.by(() => {
		if (!speech || tstate !== 'done' || !speech.engine) return '';
		const by =
			speech.engine === 'local'
				? t('speech.made_local', { model: speech.model })
				: t('speech.made_service', { model: speech.model });
		return speech.language
			? `${by} ${t('speech.made_language', { language: languageName(speech.language, speech.language) })}`
			: by;
	});

	/* ── Player actions ── */

	function jumpToLine(startMS: number) {
		player?.seek(Math.max(0, startMS / 1000));
	}

	const speechWaits = $derived(
		tstate === 'pending' || speech?.summary_state === 'pending' || speech?.sentiment_state === 'pending'
	);
	$effect(() => {
		const id = primaryRec?.id;
		if (!speechWaits || !id) return;
		const timer = setInterval(() => speechBusy || void loadSpeech(id), 3000);
		return () => clearInterval(timer);
	});

	async function askSpeech(what: 'transcript' | 'summary') {
		if (!primaryRec) return;
		const asked = ++speechAsked;
		speechBusy = what;
		speechStatus = '';
		try {
			const result =
				what === 'transcript'
					? await requestTranscript('recording', primaryRec.id)
					: await requestSummary('recording', primaryRec.id);
			if (asked !== speechAsked) return;
			speech = result;
			speechStatusTone = 'ok';
			speechStatus = what === 'transcript' ? t('speech.transcript_requested') : t('speech.summary_requested');
		} catch (err) {
			speechStatusTone = 'error';
			speechStatus = err instanceof Error && err.message ? err.message : t('speech.request_failed');
		} finally {
			speechBusy = '';
		}
	}

	async function onDeleteRecording(rec: Recording) {
		try {
			if ((await askAndDelete(rec.id, (on) => (deletingRec = on))) !== 'deleted') return;
			const shown = primaryRec?.id === rec.id;
			recordings = recordings.filter((r) => r.id !== rec.id);
			if (!shown) return;
			// The next recording of the call takes its place, with its own transcript
			speechAsked++;
			speech = null;
			speechStatus = '';
			playing = false;
			currentTime = 0;
			audioFailed = false;
			if (primaryRec && playable(primaryRec)) await loadSpeech(primaryRec.id);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('recordings.action_failed'));
		}
	}

	const techFacts = $derived.by((): Fact[] => {
		if (!call) return [];
		return [
			{ label: t('calls.col_direction'), value: word(DIRECTION_KEY, call.direction, t) },
			{
				label: t('calls.col_outcome'),
				value: outcomeKey(call.outcome) ? t(outcomeKey(call.outcome)) : call.outcome
			},
			{ label: t('calls.ended_by'), value: call.ended_by ? word(ENDED_BY_KEY, call.ended_by, t) : '' },
			{ label: t('calls.ring_time'), value: formatDuration(seconds(call.ring_ms)) },
			{ label: t('calls.col_talk'), value: call.talk_ms > 0 ? formatDuration(seconds(call.talk_ms)) : '' },
			{ label: t('calls.department'), value: names.department(call.department_id) },
			{ label: t('calls.col_trunk'), value: call.trunk_name || names.trunk(call.trunk_id) },
			{ label: t('calls.did'), value: phoneText(call.did) },
			{ label: t('calls.caller_id_received'), value: phoneText(call.caller_id_received) },
			{ label: t('calls.caller_id_presented'), value: phoneText(call.caller_id_presented) },
			{ label: t('calls.cause'), value: call.cause ? formatNumber(call.cause) : '' },
			{ label: t('calls.call_id'), value: idSnippet }
		];
	});

	function qualityLevelText(level: 'good' | 'fair' | 'poor'): string {
		if (level === 'good') return t('supervisor.quality_good');
		if (level === 'fair') return t('supervisor.quality_fair');
		return t('supervisor.quality_poor');
	}
</script>

{#snippet idSnippet()}{#if call}<ValueCopy value={call.id} label={t('calls.call_id')} />{/if}{/snippet}

{#if !canSeeCalls && notFound}
	<NoAccess />
{:else}
	<div class="page call-detail-page" data-lang={i18n.lang}>
		<a class="back-link" href={link('/supervisor/calls')}>
			<svg
				viewBox="0 0 24 24"
				width="15"
				height="15"
				fill="none"
				stroke="currentColor"
				stroke-width="1.8"
				stroke-linecap="round"
				stroke-linejoin="round"
				aria-hidden="true"
			>
				<path d="M19 12H5m0 0 6 6m-6-6 6-6" />
			</svg>
			{t('server.nav.entry_calls')}
		</a>

		{#if loading}
			<div class="detail-skel" aria-busy="true">
				<span class="skel-bar skel-h1"></span>
				<span class="skel-bar skel-meta"></span>
				<div class="skel-block"></div>
				<div class="skel-block"></div>
			</div>
		{:else if notFound}
			<div class="state-box">
				<h1>{t('supervisor.call_not_found_title')}</h1>
				<p>{t('supervisor.call_not_found_body')}</p>
				<button
					type="button"
					class="rail-btn"
					onclick={() => {
						// eslint-disable-next-line svelte/no-navigation-without-resolve
						void goto(link('/supervisor/calls'));
					}}
				>
					{t('supervisor.call_back_to_list')}
				</button>
			</div>
		{:else if loadError || !call || !primary}
			<div class="state-box" role="alert">
				<p>{loadError ?? t('calls.detail_failed')}</p>
				<button type="button" class="rail-btn" onclick={() => void loadAll(callId)}>
					{t('errors.try_again')}
				</button>
			</div>
		{:else}
			<!-- Header -->
			<header class="detail-head">
				<div class="detail-head-main">
					<h1><bdi dir={textDir(primary.name)}>{primary.name}</bdi></h1>
					<div class="detail-meta">
						{#if primary.number}
							<span class="num"><bdi dir="ltr">{primary.number}</bdi></span>
						{/if}
						<span><Time value={call.started_at} /></span>
						<span class="num">
							{t('supervisor.call_detail_duration', { duration: formatCallClock(durationSec) })}
						</span>
						{#if missed}
							<span class="meta-missed">
								{outcomeKey(call.outcome) ? t(outcomeKey(call.outcome)) : t('supervisor.calls_filter_missed')}
							</span>
						{:else if handler}
							<span>{t('supervisor.call_detail_handled_by', { name: handler })}</span>
						{/if}
					</div>
				</div>

				{#if dialNumber}
					<a class="rail-btn callback-btn" href={link(`/phone?dial=${encodeURIComponent(dialNumber)}`)}>
						<svg
							viewBox="0 0 24 24"
							width="15"
							height="15"
							fill="none"
							stroke="currentColor"
							stroke-width="1.8"
							stroke-linecap="round"
							stroke-linejoin="round"
							aria-hidden="true"
						>
							<path
								d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7A2 2 0 0 1 22 16.92z"
							/>
						</svg>
						{t('supervisor.call_detail_call_back')}
					</a>
				{/if}
			</header>

			<!-- Call path -->
			{#if pathSteps.length > 0}
				<section class="detail-section" aria-labelledby="sec-call-path">
					<div class="sec-head">
						<h2 id="sec-call-path">{t('supervisor.call_detail_path')}</h2>
					</div>
					<ol
						class="journey"
						style:--journey-steps={pathSteps.length}
						aria-label={t('supervisor.call_detail_path')}
					>
						{#each pathSteps as step, idx (idx)}
							<li class={['journey-step', step.kind === 'end' && 'is-end']}>
								<span class="journey-time num">{formatTime(step.at, { seconds: true })}</span>
								<span class="journey-rail" aria-hidden="true">
									<span class="journey-dot"></span>
								</span>
								<div class="journey-body">
									<strong class="journey-title">{step.title}</strong>
									{#if step.detail}
										<span class="journey-detail">{step.detail}</span>
									{/if}
									{#if step.kind === 'end' && call.outcome === 'bridge_refused'}
										<span class="journey-detail"
											>{t('calls.bridge_refused_hint', { field: t('bridges.exposed') })}</span
										>
									{/if}
								</div>
							</li>
						{/each}
					</ol>
				</section>
			{/if}

			<!-- Recording -->
			{#if primaryRec}
				<section class="detail-section" aria-labelledby="sec-recording">
					<div class="sec-head">
						<h2 id="sec-recording">{t('supervisor.call_detail_recording')}</h2>
						{#if canDeleteRecording}
							<button
								type="button"
								class="quiet-danger-btn"
								disabled={deletingRec}
								onclick={() => void onDeleteRecording(primaryRec)}
							>
								{t('recordings.delete')}
							</button>
						{/if}
					</div>

					{#if playable(primaryRec)}
						<AudioPlayer
							bind:this={player}
							bind:currentTime
							bind:playing
							bind:failed={audioFailed}
							src={audioHref(primaryRec.id)}
							label={t('recordings.player_label', {
								from: partyText(primaryRec.from),
								to: partyText(primaryRec.to)
							})}
							length={primaryRec.duration_ms / 1000 || durationSec}
							speed
							download={{ href: downloadHref(primaryRec.id), name: fileName(primaryRec) }}
						/>

						{#if audioFailed}
							<p class="rec-note">{t('recordings.player_failed')}</p>
						{/if}

						<div class="rec-meta-notes">
							{#if primaryRec.stereo}
								<p class="rec-note">
									{t('recordings.player_stereo', {
										left: partyText(primaryRec.from),
										right: partyText(primaryRec.to)
									})}
								</p>
							{/if}
							{#if primaryRec.missing_sides.length > 0}
								<p class="rec-note"><MissingSides recording={primaryRec} /></p>
							{/if}
							{#if primaryRec.reason === 'on_demand'}
								<p class="rec-note">
									{t('recordings.reason_on_demand', {
										name: primaryRec.started_by_extension_id
											? names.extension(primaryRec.started_by_extension_id) ||
												primaryRec.started_by_extension_id
											: t('recordings.someone')
									})}
								</p>
							{/if}
							{#if primaryRec.size_bytes > 0 || primaryRec.encrypted}
								<p class="rec-note">
									{joinParts([
										primaryRec.size_bytes > 0 ? formatBytes(primaryRec.size_bytes) : '',
										primaryRec.encrypted ? t('recordings.fact_encrypted') : ''
									])}
								</p>
							{/if}
							{#if primaryRec.pauses.length > 0}
								<ul class="pause-list" aria-label={t('recordings.pauses_label')}>
									{#each primaryRec.pauses as p, i (i)}
										<li class="rec-note num">
											{t('recordings.pause_span', {
												from: formatClock(p.from_ms / 1000),
												to: formatClock(p.to_ms / 1000)
											})}
										</li>
									{/each}
								</ul>
							{/if}
						</div>
					{:else}
						<div class="rec-unavailable">
							<Status tone={stateTone(primaryRec.state)} label={t(STATE_KEY[primaryRec.state])} />
							<p class="rec-note">
								{primaryRec.error ? t(errorKey(primaryRec.error)) : t('recordings.not_playable')}
							</p>
						</div>
					{/if}
				</section>
			{/if}

			<!-- Transcript -->
			{#if primaryRec && playable(primaryRec)}
				<section class="detail-section" aria-labelledby="sec-transcript">
					<div class="sec-head">
						<h2 id="sec-transcript">{t('speech.transcript_title')}</h2>
						{#if tstate === 'done' && lines.length > 0}
							<span class="sec-hint">{t('supervisor.transcript_click_to_jump')}</span>
						{/if}
					</div>

					{#if tstate === 'done' && lines.length > 0}
						<ol class="transcript-list">
							{#each lines as line, idx (idx)}
								<li>
									<button
										type="button"
										class={['tr-line', idx === activeLineIndex && 'is-active']}
										aria-current={idx === activeLineIndex ? 'true' : undefined}
										onclick={() => jumpToLine(line.start_ms)}
									>
										<span class="tr-time num">{formatCallClock(line.start_ms / 1000)}</span>
										<span class="tr-content">
											{#if line.speaker}
												<strong class="tr-speaker">{line.speaker}</strong>
											{/if}
											<span class="tr-text">{line.text}</span>
										</span>
									</button>
								</li>
							{/each}
						</ol>

						{#if speech && speech.summary_state === 'done' && speech.summary}
							<div class="summary-box">
								<h3 class="summary-heading">{t('speech.summary_title')}</h3>
								<p class="summary-body">{speech.summary}</p>
							</div>
						{:else if speech?.summary_state === 'pending'}
							<p class="rec-note" aria-live="polite">{t('speech.summary_pending')}</p>
						{:else if speech?.summary_state === 'failed'}
							<p class="rec-note">
								{t('speech.summary_failed', { reason: t(reasonKey(speech.summary_error)) })}
							</p>
						{/if}
						{#if speech}
							<CallMood result={speech} small />
						{/if}
					{:else if tstate === 'done'}
						<p class="rec-note">{t('speech.transcript_silent')}</p>
					{:else if tstate === 'pending'}
						<p class="rec-note" aria-live="polite">{t('speech.transcript_pending')}</p>
					{:else if tstate === 'failed' && speech}
						<p class="rec-note">{t('speech.transcript_failed', { reason: t(reasonKey(speech.error)) })}</p>
					{:else}
						<p class="rec-note">{t('speech.transcript_none')}</p>
					{/if}

					<div class="speech-foot">
						{#if madeBy}
							<span class="rec-note">{madeBy}</span>
						{/if}
						<div class="speech-actions">
							{#if tstate !== 'pending'}
								<button
									type="button"
									class="rail-btn sm"
									disabled={speechBusy !== ''}
									onclick={() => void askSpeech('transcript')}
								>
									{tstate === 'none' ? t('speech.make_transcript') : t('speech.make_transcript_again')}
								</button>
							{/if}
							{#if speech && speech.summary_available && tstate === 'done' && speech.text && speech.summary_state !== 'pending'}
								<button
									type="button"
									class="rail-btn sm"
									disabled={speechBusy !== ''}
									onclick={() => void askSpeech('summary')}
								>
									{speech.summary_state === 'done'
										? t('speech.make_summary_again')
										: t('speech.make_summary')}
								</button>
							{/if}
						</div>
					</div>
					{#if speechStatus}
						<FormStatus message={speechStatus} tone={speechStatusTone} />
					{/if}
				</section>
			{/if}

			<!-- Call quality -->
			{#if qualityStrip}
				{@const q = qualityStrip.quality}
				{@const mosText = formatNumber(q.mos, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}
				{@const lineLabel = call.trunk_name || names.trunk(call.trunk_id) || t('calls.direction_internal')}
				{@const codecLabel = formatCodecName(q.codec, q.relayed, t('supervisor.quality_relayed'))}
				<section class="detail-section quality-section" aria-labelledby="sec-quality">
					<div class="sec-head">
						<h2 id="sec-quality">{t('calls.quality_title')}</h2>
					</div>

					<div class="facts-grid">
						<div class="fact-cell">
							<span class="fact-label">{t('supervisor.quality_cell_label')}</span>
							<span class="fact-value quality-val" data-testid="leg-quality" data-level={q.level}>
								<span class={['sig-bars', `is-${q.level}`]} aria-hidden="true">
									{#each [1, 2, 3, 4] as b (b)}
										<span class={['sig-bar', b <= qualityStrip.bars && 'on']}></span>
									{/each}
								</span>
								<span class="num">
									{t('supervisor.quality_score_summary', {
										level: qualityLevelText(q.level),
										mos: mosText
									})}
								</span>
							</span>
						</div>

						<div class="fact-cell">
							<span class="fact-label">{t('supervisor.quality_jitter')}</span>
							<span class="fact-value num">
								{q.average.jitter_ms !== null
									? formatMilliseconds(q.average.jitter_ms)
									: t('supervisor.quality_none')}
							</span>
						</div>

						<div class="fact-cell">
							<span class="fact-label">{t('supervisor.quality_packet_loss')}</span>
							<span class="fact-value num">
								{q.average.packets_lost_percent !== null
									? formatPercent(q.average.packets_lost_percent, { digits: 1 })
									: t('supervisor.quality_none')}
							</span>
						</div>

						<div class="fact-cell">
							<span class="fact-label">{t('supervisor.quality_audio')}</span>
							<span class="fact-value">{codecLabel || t('supervisor.quality_none')}</span>
						</div>

						<div class="fact-cell">
							<span class="fact-label">{t('supervisor.quality_line')}</span>
							<span class="fact-value">{lineLabel}</span>
						</div>
					</div>

					{#if q.reason || q.worst.reason}
						<div class="quality-detail-note">
							<p class="rec-note">{qualityLine(q, t)}</p>
							<p class="rec-note num">
								{t('calls.quality_worst')}:
								{q.worst.reason
									? t('calls.quality_worst_value', {
											start: formatClock(Math.floor(q.worst.offset_ms / 1000)),
											score: formatNumber(q.worst.mos, {
												minimumFractionDigits: 1,
												maximumFractionDigits: 2
											}),
											reason: t(QUALITY_REASON_KEY[q.worst.reason])
										})
									: t('calls.quality_worst_plain', {
											start: formatClock(Math.floor(q.worst.offset_ms / 1000)),
											score: formatNumber(q.worst.mos, {
												minimumFractionDigits: 1,
												maximumFractionDigits: 2
											})
										})}
							</p>
						</div>
					{/if}
				</section>
			{/if}

			<!-- Collapsible technical details (preserves Call ID, SIP cause, legs) -->
			<details class="tech-details">
				<summary>
					<svg
						class="tech-chev"
						viewBox="0 0 24 24"
						width="14"
						height="14"
						fill="none"
						stroke="currentColor"
						stroke-width="2"
						stroke-linecap="round"
						stroke-linejoin="round"
						aria-hidden="true"
					>
						<path d="m9 6 6 6-6 6" />
					</svg>
					{t('supervisor.call_detail_technical')}
				</summary>
				<div class="tech-body">
					<Facts items={techFacts} />
					{#if (call.legs?.length ?? 0) > 0}
						<h3 class="tech-subhead">{t('calls.legs')}</h3>
						<ol class="tech-legs">
							{#each call.legs ?? [] as leg, i (leg.channel_id || i)}
								<li>
									<strong>{word(ROLE_KEY, leg.role, t)}</strong>
									<span class="num">
										{(leg.extension_id && names.extension(leg.extension_id)) ||
											phoneText(leg.number) ||
											leg.trunk_name ||
											names.trunk(leg.trunk_id)}
									</span>
									{#if leg.device_name}
										<span>{leg.device_name}</span>
									{/if}
									{#if leg.result}
										<span class="leg-res">{word(RESULT_KEY, leg.result, t)}</span>
									{/if}
								</li>
							{/each}
						</ol>
					{/if}
					{#if canSeeCalls}
						<CallTrace callId={call.id} startedAt={call.started_at} />
					{/if}
				</div>
			</details>
		{/if}
	</div>
{/if}

<style>
	.call-detail-page {
		max-width: 720px;
		width: 100%;
		gap: 24px;
	}

	.back-link {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		width: fit-content;
		font-size: 13px;
		font-weight: 500;
		color: var(--np-ink-2);
		text-decoration: none;
	}
	.back-link:hover {
		color: var(--np-ink);
	}

	/* Header */
	.detail-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 16px;
		flex-wrap: wrap;
	}
	.detail-head-main {
		display: grid;
		gap: 8px;
		min-width: 0;
		flex: 1 1 320px;
	}
	.detail-head h1 {
		font-family: var(--np-font-display);
		font-size: 28px;
		font-weight: 600;
		letter-spacing: -0.02em;
		line-height: 1.15;
		color: var(--np-ink);
		margin: 0;
		overflow-wrap: anywhere;
	}
	.detail-meta {
		display: flex;
		flex-wrap: wrap;
		gap: 6px 14px;
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.meta-missed {
		color: var(--np-amber);
		font-weight: 500;
	}

	.rail-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		min-height: var(--control-h);
		padding: 0 var(--control-pad-x);
		border: 1px solid transparent;
		border-radius: var(--btn-radius);
		background: var(--btn-bg);
		color: var(--btn-ink);
		font: inherit;
		font-size: 13px;
		font-weight: var(--control-weight);
		text-decoration: none;
		cursor: pointer;
		white-space: nowrap;
		transition: background 0.12s ease;
	}
	.rail-btn:hover:not(:disabled) {
		background: var(--btn-hover-bg);
	}
	@media (forced-colors: active) {
		.rail-btn {
			border-color: ButtonText;
		}
	}
	.rail-btn:disabled {
		opacity: 0.55;
		cursor: default;
	}
	.rail-btn.sm {
		min-height: var(--control-h-sm);
		padding: 0 var(--control-pad-x-sm);
	}

	.quiet-danger-btn {
		border: 0;
		background: none;
		padding: 4px 6px;
		font: inherit;
		font-size: 12px;
		font-weight: 500;
		color: var(--np-red-ink);
		cursor: pointer;
	}
	.quiet-danger-btn:hover:not(:disabled) {
		text-decoration: underline;
	}

	/* Sections */
	.detail-section {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	.sec-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 12px;
		padding-bottom: 10px;
		border-bottom: 1px solid var(--np-line);
	}
	.sec-head h2 {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
		letter-spacing: 0.01em;
		margin: 0;
	}
	.sec-hint {
		font-size: 12px;
		color: var(--np-ink-2);
	}

	/* Call path horizontal timeline (stacks vertically on phones) */
	.journey {
		list-style: none;
		margin: 0;
		padding: 4px 0 12px;
		border-bottom: 1px solid var(--np-line);
		display: grid;
		grid-template-columns: repeat(var(--journey-steps, 4), minmax(0, 1fr));
		gap: 0;
	}
	.journey-step {
		position: relative;
		display: grid;
		/* The last row takes the rest, so a wrapped detail moves no dot */
		grid-template-rows: auto 20px 1fr;
		align-items: center;
		padding-inline-end: 12px;
		min-width: 0;
	}
	.journey-time {
		font-size: 12px;
		color: var(--np-ink-2);
		margin-bottom: 6px;
	}
	.journey-rail {
		position: relative;
		display: flex;
		align-items: center;
		height: 16px;
		margin-bottom: 8px;
	}
	.journey-step:not(:last-child) .journey-rail::after {
		content: '';
		position: absolute;
		inset-inline-start: 10px;
		inset-inline-end: -12px;
		top: 50%;
		height: 1px;
		background: var(--np-line-strong);
	}
	.journey-dot {
		position: relative;
		z-index: 1;
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-ink);
		flex: none;
	}
	.journey-step.is-end .journey-dot {
		background: var(--np-bg);
		border: 1.5px solid var(--np-ink-2);
	}
	.journey-body {
		display: grid;
		gap: 3px;
		align-self: start;
		min-width: 0;
	}
	.journey-title {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink);
		overflow-wrap: break-word;
	}
	.journey-detail {
		font-size: 12px;
		color: var(--np-ink-2);
		overflow-wrap: break-word;
	}

	/* Audio player */
	.rec-meta-notes {
		display: grid;
		gap: 4px;
	}
	.rec-note {
		margin: 0;
		font-size: 13px;
		color: var(--np-ink-2);
	}
	.pause-list {
		margin: 0;
		padding-inline-start: 18px;
		display: grid;
		gap: 2px;
	}
	.rec-unavailable {
		display: flex;
		align-items: center;
		gap: 12px;
		padding-block: 12px;
	}

	/* Transcript */
	.transcript-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}
	.transcript-list li {
		border-bottom: 1px solid var(--np-line);
	}
	.tr-line {
		width: 100%;
		display: grid;
		grid-template-columns: 52px minmax(0, 1fr);
		gap: 12px;
		padding: 11px 8px;
		border: 0;
		background: transparent;
		text-align: start;
		font: inherit;
		color: inherit;
		cursor: pointer;
		border-radius: var(--radius);
		transition: background 0.12s ease;
	}
	.tr-line:hover {
		background: var(--np-fill);
	}
	/* The line playing now: filled, and its time and words in bold, so it is not colour alone (#928) */
	.tr-line.is-active {
		background: var(--np-fill);
	}
	.tr-line.is-active .tr-time {
		color: var(--np-ink);
		font-weight: 600;
	}
	.tr-line.is-active .tr-text {
		font-weight: 500;
	}
	@media (forced-colors: active) {
		.tr-line.is-active {
			outline: 2px solid Highlight;
			outline-offset: -2px;
		}
	}
	.tr-time {
		font-size: 12px;
		color: var(--np-ink-2);
		padding-top: 2px;
	}
	.tr-content {
		display: grid;
		gap: 3px;
		min-width: 0;
	}
	.tr-speaker {
		font-size: 13px;
		font-weight: var(--strong);
		color: var(--np-ink);
	}
	.tr-text {
		font-size: 14px;
		line-height: 1.45;
		color: var(--np-ink);
		overflow-wrap: anywhere;
	}
	.summary-box {
		display: grid;
		gap: 6px;
		margin-top: 12px;
	}
	.summary-heading {
		margin: 0;
		font-size: 12px;
		font-weight: 600;
		color: var(--np-ink-2);
	}
	.summary-body {
		margin: 0;
		font-size: 13px;
		line-height: 1.5;
		color: var(--np-ink);
		white-space: pre-line;
	}
	.speech-foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}
	.speech-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}

	/* Call quality 5-cell strip */
	.quality-section {
		gap: 0;
	}
	.facts-grid {
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		border-bottom: 1px solid var(--np-line);
	}
	.fact-cell {
		display: grid;
		gap: 6px;
		padding: 14px 12px;
		border-inline-end: 1px solid var(--np-line);
		min-width: 0;
	}
	.fact-cell:first-child {
		padding-inline-start: 0;
	}
	.fact-cell:last-child {
		border-inline-end: 0;
		padding-inline-end: 0;
	}
	.fact-label {
		font-size: 12px;
		color: var(--np-ink-2);
	}
	.fact-value {
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink);
		overflow-wrap: break-word;
	}
	.quality-val {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		flex-wrap: wrap;
	}
	.sig-bars {
		display: inline-flex;
		align-items: flex-end;
		gap: 2px;
		height: 13px;
		flex: none;
	}
	.sig-bar {
		width: 3px;
		border-radius: 1px;
		background: var(--np-line-strong);
	}
	.sig-bar:nth-child(1) {
		height: 4px;
	}
	.sig-bar:nth-child(2) {
		height: 7px;
	}
	.sig-bar:nth-child(3) {
		height: 10px;
	}
	.sig-bar:nth-child(4) {
		height: 13px;
	}
	.sig-bars.is-good .sig-bar.on {
		background: var(--np-lime-ink);
	}
	.sig-bars.is-fair .sig-bar.on {
		background: var(--np-amber);
	}
	.sig-bars.is-poor .sig-bar.on {
		background: var(--np-red-ink);
	}
	.quality-detail-note {
		display: grid;
		gap: 4px;
		margin-top: 12px;
	}

	/* Technical details disclosure */
	.tech-details {
		border-top: 1px solid var(--np-line);
		padding-top: 14px;
	}
	.tech-details summary {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: 13px;
		font-weight: 500;
		color: var(--np-ink-2);
		cursor: pointer;
		list-style: none;
	}
	.tech-chev {
		transition: transform 0.14s ease;
	}
	.tech-details[open] .tech-chev {
		transform: rotate(90deg);
	}
	.tech-details summary::-webkit-details-marker {
		display: none;
	}
	.tech-details summary:hover {
		color: var(--np-ink);
	}
	.tech-body {
		margin-top: 14px;
		display: grid;
		gap: 14px;
	}
	.tech-subhead {
		margin: 0;
		font-size: 13px;
		font-weight: 600;
		color: var(--np-ink-2);
	}
	.tech-legs {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 6px;
		font-size: 13px;
	}
	.tech-legs li {
		display: flex;
		flex-wrap: wrap;
		gap: 6px 10px;
		color: var(--np-ink);
	}
	.leg-res {
		color: var(--np-ink-2);
	}

	.num {
		font-variant-numeric: tabular-nums;
	}

	/* Skeleton & states */
	.detail-skel {
		display: grid;
		gap: 14px;
	}
	.skel-bar {
		display: block;
		border-radius: var(--radius);
		background: var(--np-fill);
	}
	.skel-h1 {
		height: 30px;
		width: 240px;
	}
	.skel-meta {
		height: 16px;
		width: 340px;
		max-width: 100%;
	}
	.skel-block {
		height: 84px;
		border-radius: var(--radius);
		background: var(--np-fill);
	}
	.state-box {
		display: grid;
		justify-items: start;
		gap: 10px;
		padding: 20px 0;
		color: var(--np-ink-2);
	}
	.state-box h1 {
		font-family: var(--np-font-display);
		font-size: 22px;
		color: var(--np-ink);
		margin: 0;
	}
	.state-box p {
		margin: 0;
	}

	/* Phone responsive: clean vertical Call path + 2-column quality grid */
	@media (max-width: 767px) {
		.journey {
			grid-template-columns: 1fr;
			gap: 0;
			padding-bottom: 4px;
		}
		.journey-step {
			grid-template-columns: 20px minmax(0, 1fr);
			grid-template-rows: auto auto;
			column-gap: 10px;
			padding: 0 0 16px 0;
		}
		.journey-step:last-child {
			padding-bottom: 6px;
		}
		.journey-rail {
			grid-column: 1;
			grid-row: 1 / span 2;
			height: 100%;
			margin: 0;
			align-items: flex-start;
			padding-top: 4px;
		}
		.journey-step:not(:last-child) .journey-rail::after {
			inset-inline-start: 3.5px;
			inset-inline-end: auto;
			top: 14px;
			bottom: -16px;
			width: 1px;
			height: auto;
		}
		.journey-time {
			grid-column: 2;
			grid-row: 1;
			margin: 0;
		}
		.journey-body {
			grid-column: 2;
			grid-row: 2;
		}

		.facts-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.fact-cell {
			padding: 12px 10px;
			border-bottom: 1px solid var(--np-line);
		}
		.fact-cell:first-child {
			padding-inline-start: 0;
		}
		.fact-cell:nth-child(even) {
			border-inline-end: 0;
		}
		.fact-cell:last-child {
			border-bottom: 0;
		}
	}
</style>
