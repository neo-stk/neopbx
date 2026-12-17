<!--
  Web caller test page (/dev/web-caller): a developer page that runs the
  softphone (lib/softphone) on its own and shows every state it has:
  the connection, the microphone, the audio devices and each call with
  its quality numbers. A person can place, take, hold, switch and
  transfer calls and send keys. Like the component kit it is in the dev
  server and in NEOPBX_KIT=1 builds only.

  The browser call tests (e2e/calls) drive the same page and read the
  softphone through window.neopbxWebCaller.
-->
<script lang="ts">
	import { formatMilliseconds, formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { browserSoftphoneDeps } from '#lib/softphone/browser.ts';
	import {
		CALL_LABEL,
		EMERGENCY_NOTICE_KEY,
		END_KEY,
		ERROR_KEY,
		NOTICE_KEY,
		MICROPHONE_LABEL,
		REGISTRATION_LABEL
	} from '#lib/softphone/labels.ts';
	import { dialTarget } from '#lib/softphone/sip.ts';
	import { SoftphoneState } from '#lib/softphone/softphone.svelte.ts';
	import { SoftphoneError, type CallSnapshot } from '#lib/softphone/types.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select, { type SelectOption } from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import QualityBars from '#lib/webcaller/QualityBars.svelte';

	const sp = new SoftphoneState(browserSoftphoneDeps());
	const s = $derived(sp.snapshot);

	$effect(() => {
		(window as unknown as { neopbxWebCaller?: SoftphoneState }).neopbxWebCaller = sp;
		sp.start();
		return () => {
			sp.destroy();
			delete (window as unknown as { neopbxWebCaller?: SoftphoneState }).neopbxWebCaller;
		};
	});

	const reg = $derived(REGISTRATION_LABEL[s.registration]);
	const mic = $derived(MICROPHONE_LABEL[s.microphone]);
	const running = $derived(s.registration !== 'off' && s.registration !== 'failed');

	/** An error of an action as a sentence. */
	function sentence(err: unknown): string {
		if (err instanceof SoftphoneError) return t(ERROR_KEY[err.code]);
		return t('web_caller_dev.action_failed');
	}

	let number = $state('');
	let numberError = $state<string | undefined>(undefined);
	let callMessage = $state('');

	async function place(event: SubmitEvent) {
		event.preventDefault();
		callMessage = '';
		if (!dialTarget(number)) {
			numberError = t('web_caller_dev.number_invalid');
			return;
		}
		numberError = undefined;
		try {
			await sp.phone.call(number);
			number = '';
		} catch (err) {
			callMessage = sentence(err);
		}
	}

	let keys = $state<Record<string, string>>({});
	let transferTo = $state<Record<string, string>>({});
	let rowMessage = $state<Record<string, string>>({});

	function act(id: string, fn: () => unknown) {
		rowMessage[id] = '';
		try {
			const out = fn();
			if (out instanceof Promise) out.catch((err: unknown) => (rowMessage[id] = sentence(err)));
		} catch (err) {
			rowMessage[id] = sentence(err);
		}
	}

	function sendKeys(event: SubmitEvent, id: string) {
		event.preventDefault();
		const k = (keys[id] ?? '').trim();
		if (!/^[0-9*#]+$/.test(k)) {
			rowMessage[id] = t('web_caller_dev.keys_invalid');
			return;
		}
		act(id, () => sp.phone.sendDTMF(id, k));
		keys[id] = '';
	}

	function transfer(event: SubmitEvent, id: string) {
		event.preventDefault();
		const target = transferTo[id] ?? '';
		if (!dialTarget(target)) {
			rowMessage[id] = t('web_caller_dev.number_invalid');
			return;
		}
		act(id, () => sp.phone.blindTransfer(id, target));
	}

	const live = (c: CallSnapshot) => c.state !== 'ended';
	const talking = (c: CallSnapshot) => ['active', 'held', 'remote_held'].includes(c.state);
	const others = (c: CallSnapshot) => s.calls.filter((o) => o.id !== c.id && talking(o));

	const deviceOptions = (list: { id: string; label: string }[]): SelectOption[] => [
		{ value: '', label: t('web_caller_dev.default_device') },
		...list.map((d, i) => ({
			value: d.id,
			label: d.label || t('web_caller_dev.device_unnamed', { n: formatNumber(i + 1) })
		}))
	];

	function quality(c: CallSnapshot): string {
		const q = c.quality;
		if (!q || q.rtt_ms === null) return t('web_caller_dev.quality_unknown');
		return t('web_caller_dev.quality', {
			rtt: formatMilliseconds(q.rtt_ms),
			jitter: formatMilliseconds(q.jitter_ms ?? 0),
			loss: formatPercent(q.packets_lost_percent ?? 0, { digits: 1 }),
			codec: q.codec ?? ''
		});
	}
</script>

<div class="page web-caller-dev">
	<div class="page-head">
		<h1>{t('web_caller_dev.title')}</h1>
		<p class="page-description">{t('web_caller_dev.description')}</p>
	</div>

	<section class="section" aria-labelledby="connection-title">
		<h2 id="connection-title">{t('web_caller_dev.connection_title')}</h2>
		<p
			class="line"
			data-testid="registration"
			data-state={s.registration}
			data-since={s.reconnecting_since ?? ''}
			data-hangups-waiting={s.hangups_waiting}
		>
			<Status tone={reg.tone} label={t(reg.key)} />
			{#if s.extension}<span class="muted"
					>{t('web_caller_dev.extension', { extension: s.extension, name: s.display_name ?? '' })}</span
				>{/if}
		</p>
		{#if s.error}<p class="note" data-testid="registration-error">{t(ERROR_KEY[s.error])}</p>{/if}
		{#if s.emergency_notice}<p
				class="note"
				data-testid="emergency-notice"
				data-code={s.emergency_notice.code}
				role="alert"
			>
				{t(EMERGENCY_NOTICE_KEY[s.emergency_notice.code])}
			</p>{/if}
		{#if s.notice}<p class="note" data-testid="notice" data-code={s.notice.code} data-seq={s.notice.seq}>
				{t(NOTICE_KEY[s.notice.code])}
			</p>{/if}
		<div class="actions">
			{#if s.registration === 'other_tab'}
				<Button icon="swap_horiz" onclick={() => sp.phone.takeOver()}>{t('web_caller_dev.take_over')}</Button>
			{:else if running}
				<Button icon="link_off" onclick={() => sp.phone.stop()}>{t('web_caller_dev.disconnect')}</Button>
			{:else}
				<Button icon="link" onclick={() => sp.phone.start()}>{t('web_caller_dev.connect')}</Button>
			{/if}
		</div>
	</section>

	<section class="section" aria-labelledby="audio-title">
		<h2 id="audio-title">{t('web_caller_dev.audio_title')}</h2>
		<p class="line" data-testid="microphone" data-state={s.microphone}>
			<span>{t('web_caller_dev.microphone')}</span>
			<Status tone={mic.tone} label={t(mic.key)} />
		</p>
		{#if s.microphone !== 'granted'}
			<div class="actions">
				<Button onclick={() => void sp.phone.requestMicrophone()}
					>{t('web_caller_dev.allow_microphone')}</Button
				>
			</div>
		{/if}
		<div class="fields">
			<Field label={t('web_caller_dev.microphone')} width="host">
				{#snippet children(f)}
					<Select
						{...f}
						options={deviceOptions(s.microphones)}
						value={s.microphone_id}
						onchange={(e) => void sp.phone.selectMicrophone(e.currentTarget.value)}
					/>
				{/snippet}
			</Field>
			{#if s.can_choose_speaker}
				<Field label={t('web_caller_dev.speaker')} width="host">
					{#snippet children(f)}
						<Select
							{...f}
							options={deviceOptions(s.speakers)}
							value={s.speaker_id}
							onchange={(e) => void sp.phone.selectSpeaker(e.currentTarget.value)}
						/>
					{/snippet}
				</Field>
				<Field label={t('web_caller_dev.ringer')} width="host">
					{#snippet children(f)}
						<Select
							{...f}
							options={deviceOptions(s.speakers)}
							value={s.ringer_id}
							onchange={(e) => sp.phone.selectRinger(e.currentTarget.value)}
						/>
					{/snippet}
				</Field>
			{/if}
			<Checkbox
				data-testid="mute"
				label={t('web_caller_dev.mute')}
				checked={s.muted}
				onchange={(e) => sp.phone.setMuted(e.currentTarget.checked)}
			/>
		</div>
	</section>

	<section class="section" aria-labelledby="call-title">
		<h2 id="call-title">{t('web_caller_dev.call_title')}</h2>
		<form class="inline-form" onsubmit={place}>
			<Field
				label={t('web_caller_dev.number')}
				hint={t('web_caller_dev.number_hint')}
				error={numberError}
				width="medium"
			>
				{#snippet children(f)}
					<Input {...f} bind:value={number} inputmode="tel" autocomplete="off" data-testid="number" />
				{/snippet}
			</Field>
			<Button
				variant="primary"
				type="submit"
				data-testid="place-call"
				disabled={s.registration !== 'registered'}>{t('web_caller_dev.call')}</Button
			>
		</form>
		<FormStatus message={callMessage} tone="error" />
	</section>

	<section class="section" aria-labelledby="calls-title">
		<h2 id="calls-title">{t('web_caller_dev.calls_title')}</h2>
		{#if s.calls.length === 0}
			<States kind="empty" message={t('web_caller_dev.no_calls')} />
		{:else}
			<ul class="calls">
				{#each s.calls as c (c.id)}
					{@const label = CALL_LABEL[c.state]}
					<li
						class="call"
						data-testid="call"
						data-state={c.state}
						data-direction={c.direction}
						data-current={c.id === s.current}
					>
						<p class="line">
							<strong>{c.remote.name || c.remote.number || t('web_caller_dev.unknown_caller')}</strong>
							{#if c.remote.name && c.remote.number}<span class="muted">{c.remote.number}</span>{/if}
							<Status tone={label.tone} label={t(label.key)} />
						</p>
						{#if c.end}<p class="note" data-testid="call-end" data-end={c.end}>{t(END_KEY[c.end])}</p>{/if}
						{#if talking(c)}
							<QualityBars quality={c.quality} />
							<p class="note muted" data-testid="quality">{quality(c)}</p>
						{/if}
						{#if live(c)}
							<div class="actions">
								{#if c.state === 'ringing_in'}
									<Button data-testid="answer" onclick={() => act(c.id, () => sp.phone.answer(c.id))}
										>{t('web_caller_dev.answer')}</Button
									>
									<Button data-testid="decline" onclick={() => act(c.id, () => sp.phone.hangup(c.id))}
										>{t('web_caller_dev.decline')}</Button
									>
								{:else}
									{#if c.state === 'held'}
										<Button
											icon="play_arrow"
											data-testid="resume"
											onclick={() => act(c.id, () => sp.phone.resume(c.id))}
											>{t('web_caller_dev.resume')}</Button
										>
									{:else if c.state === 'active' || c.state === 'remote_held'}
										<Button
											icon="pause"
											data-testid="hold"
											onclick={() => act(c.id, () => sp.phone.hold(c.id))}>{t('web_caller_dev.hold')}</Button
										>
									{/if}
									{#each others(c) as o (o.id)}
										<Button
											icon="merge"
											onclick={() => act(c.id, () => sp.phone.attendedTransfer(c.id, o.id))}
											>{t('web_caller_dev.connect_calls', { number: o.remote.number })}</Button
										>
									{/each}
									<Button data-testid="hangup" onclick={() => act(c.id, () => sp.phone.hangup(c.id))}
										>{t('web_caller_dev.hang_up')}</Button
									>
								{/if}
							</div>
							{#if talking(c)}
								<div class="row-forms">
									<form class="inline-form" onsubmit={(e) => sendKeys(e, c.id)}>
										<Field label={t('web_caller_dev.keys')} width="short">
											{#snippet children(f)}
												<Input
													{...f}
													bind:value={keys[c.id]}
													inputmode="tel"
													autocomplete="off"
													data-testid="keys"
												/>
											{/snippet}
										</Field>
										<Button type="submit" data-testid="send-keys">{t('web_caller_dev.send_keys')}</Button>
									</form>
									<form class="inline-form" onsubmit={(e) => transfer(e, c.id)}>
										<Field label={t('web_caller_dev.transfer_to')} width="short">
											{#snippet children(f)}
												<Input
													{...f}
													bind:value={transferTo[c.id]}
													inputmode="tel"
													autocomplete="off"
													data-testid="transfer-to"
												/>
											{/snippet}
										</Field>
										<Button type="submit" icon="forward" data-testid="transfer"
											>{t('web_caller_dev.transfer')}</Button
										>
									</form>
								</div>
							{/if}
						{/if}
						<FormStatus message={rowMessage[c.id] ?? ''} tone="error" />
					</li>
				{/each}
			</ul>
		{/if}
	</section>
</div>

<style>
	.web-caller-dev h2 {
		margin: 0 0 var(--space-3);
		font-size: var(--text-md);
	}
	.line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin: 0 0 var(--space-2);
	}
	.note {
		margin: 0 0 var(--space-2);
		max-width: var(--measure);
	}
	.muted {
		color: var(--text-muted);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-block: var(--space-2);
	}
	.fields {
		display: grid;
		gap: var(--space-3);
		margin-block-start: var(--space-3);
	}
	/* The button sits in the row of the input, not of the hint or the
	   error under it: the field's lines are rows of the form (subgrid) */
	.inline-form {
		display: grid;
		grid-template-columns: minmax(0, max-content) max-content;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.inline-form > :global(.form-group) {
		display: grid;
		grid-row: span 4;
		grid-template-rows: subgrid;
		gap: var(--space-1);
		margin: 0;
	}
	.inline-form > :global(button) {
		grid-column: 2;
		grid-row: 2;
	}
	.row-forms {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3) var(--space-5);
	}
	.calls {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--rule);
	}
	.call {
		padding-block: var(--space-3);
		border-bottom: 1px solid var(--rule);
	}
</style>
