<!--
  The dial pad, the caller's home: on the phone the status at the top; the typed number, large; under it up to three
  matches from the colleagues, the phonebooks and the recent calls, the
  best one shaded (Enter calls it), or with nothing typed the last number
  dialled as a quiet redial row, a number on the clipboard as a row when
  the browser lets the page read it, else the word Paste; the keys; the lime
  Call button. In the
  desktop's left column during a call the keys send tones to the call.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { listPhonebook, type PhonebookEntry } from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { matchDigits } from '#lib/webcaller/dial.ts';
	import { offersChoice } from '#lib/webcaller/callfrom.ts';
	import CallButton from './CallButton.svelte';
	import CallFrom from './CallFrom.svelte';
	import { canPaste, markHandled, offeredNumber, readNumber } from './clipboard.ts';
	import Glyph from './Glyph.svelte';
	import Keypad from './Keypad.svelte';
	import { dialMatches, type DialMatch } from './matches.ts';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import { recent } from './recent.svelte.ts';
	import StatusButton from './StatusButton.svelte';
	import TypedNumber from './TypedNumber.svelte';
	import { ui, upCalls } from './ui.svelte.ts';

	let { column = false }: { column?: boolean } = $props();

	const snap = $derived(caller.phone?.snapshot ?? null);
	const current = $derived(caller.phone?.currentCall ?? upCalls(snap)[0] ?? null);
	const tones = $derived(column && !!current);
	const ready = $derived(snap?.registration === 'registered');

	// An emergency number while the connection is down: no call can leave,
	// so the dial pad says so at once, the web caller connects again right
	// away, and the dial pad says when calls go out again (#1904)
	// Down: not registered after it was once, all the way through the
	// reconnect, or failed; the first sign-in of the page is not
	$effect(() => {
		if (ready) ui.wasRegistered = true;
	});
	const down = $derived(!ready && (ui.wasRegistered || snap?.registration === 'failed'));
	const emergencyDown = $derived(
		down && !!ui.number && (caller.phone?.phone.emergencyNumberOf(ui.number) ?? null) !== null
	);
	$effect(() => {
		if (emergencyDown) {
			if (!ui.emergencyDownShown) caller.phone?.phone.recoverConnection();
			ui.emergencyDownShown = true;
		} else if (ui.emergencyDownShown) {
			ui.emergencyDownShown = false;
			if (ready) ui.say(t('caller.dial.emergency_back'));
		}
	});
	const ringing = $derived(snap?.calls.some((c) => c.state === 'ringing_in') ?? false);
	const choosing = $derived(offersChoice(caller.myDevices, caller.deviceId, caller.callerIds));

	const rows = $derived(
		recent.rows((id) => caller.colleagues.find((c) => c.extension_id === id)?.number ?? '')
	);
	const recents = $derived(rows.map((r) => ({ name: r.name, number: r.callback })));
	const redial = $derived(rows.find((r) => r.kind === 'outgoing' && r.callback) ?? null);

	// The phonebooks are searched on the server as people type
	let entries = $state.raw<PhonebookEntry[]>([]);
	let gen = 0;
	$effect(() => {
		const q = ui.number.trim();
		const my = ++gen;
		if (q.length < 2 || tones) {
			entries = [];
			return;
		}
		const timer = setTimeout(() => {
			listPhonebook({ search: q, limit: 8 })
				.then((p) => {
					if (my === gen) entries = p.items;
				})
				.catch(() => undefined);
		}, 250);
		return () => clearTimeout(timer);
	});

	// Smart paste: a number on the clipboard, looked at when the dial pad
	// shows and whenever the window comes back to the front
	let clip = $state('');
	let pasteWord = $state(false);
	onMount(() => {
		pasteWord = canPaste(globalThis.navigator);
		const look = () => {
			if (document.visibilityState !== 'visible') return;
			void offeredNumber(globalThis.navigator).then((n) => (clip = n));
		};
		look();
		window.addEventListener('focus', look);
		document.addEventListener('visibilitychange', look);
		return () => {
			window.removeEventListener('focus', look);
			document.removeEventListener('visibilitychange', look);
		};
	});
	const offer = $derived(clip && clip !== redial?.callback ? clip : '');

	/** The offer is used or set aside: it does not come back for the same number */
	function settle(n: string) {
		markHandled(n);
		if (clip === n) clip = '';
	}

	// Typing while a number is offered sets the offer aside, as in the phone app
	$effect(() => {
		if (ui.number && clip) untrack(() => settle(clip));
	});

	function callOffer(n: string) {
		settle(n);
		void ui.dial(n);
	}

	async function pasteNow() {
		const n = await readNumber(globalThis.navigator);
		if (n) {
			settle(n);
			ui.paste(n);
		} else ui.say(t('mobile.dial.paste_not_a_number'));
	}

	const matches = $derived(
		tones ? [] : dialMatches(ui.number, { colleagues: caller.others, entries, recents })
	);
	const best = $derived(matches[0] ?? null);
	const letters = $derived(/\p{L}/u.test(ui.number));

	/** What Call does: the best match for a name, the number when it is one, else fill in the redial */
	const target = $derived.by((): { number: string; label: string } | null => {
		const typed = ui.number.trim();
		if (!typed) return redial ? null : null;
		if (best && (letters || matchDigits(best.number) === matchDigits(typed)))
			return { number: best.number, label: t('caller.dial.call_name', { name: best.name }) };
		if (letters) return null;
		return { number: typed, label: t('caller.dial.call_name', { name: formatPhone(typed) }) };
	});

	function call() {
		if (!ui.number.trim()) {
			if (redial) ui.number = redial.callback;
			return;
		}
		if (target) void ui.dial(target.number);
	}

	function callMatch(m: DialMatch) {
		void ui.dial(m.number);
	}

	const callLabel = $derived(
		target?.label ??
			(redial && !ui.number
				? t('caller.dial.fill_redial', { name: redial.name || formatPhone(redial.callback) })
				: t('caller.dial.call'))
	);
	const currentName = $derived(
		current
			? caller.nameOf(current.remote.number, current.remote.name) || formatPhone(current.remote.number)
			: ''
	);
</script>

<section
	class={['np-dial', tones && 'tones', column && 'column', choosing && 'choosing']}
	aria-label={tones ? t('caller.call.keypad') : t('caller.dial.title')}
>
	{#if tones}
		<p class="note">{t('caller.dial.tones_to', { name: currentName })}</p>
		<output class="readout" aria-label={t('caller.dial.tones_sent')}>{ui.dtmf}</output>
		<Keypad label={t('caller.dial.keys')} dense onkey={(k) => ui.tone(k)} pressed={ui.pressed} />
	{:else}
		{#if !column}
			<div class="top">
				<StatusButton />
			</div>
		{/if}
		<TypedNumber
			{column}
			value={ui.number}
			placeholder={t('caller.dial.empty')}
			emptyLabel={t('caller.dial.nothing_typed')}
		/>
		<CallFrom />
		<div class="assist">
			{#if emergencyDown}
				<p class="failed" role="alert">{t('softphone.error.emergency_unavailable')}</p>
			{/if}
			{#if ui.failure && !ui.number}
				<p class="failed" role="status">{ui.failure}</p>
			{/if}
			{#if ui.number}
				{#each matches as m, i (m.key)}
					<button type="button" class={['match', i === 0 && 'best']} onclick={() => callMatch(m)}>
						<span class="sr-only">{t('caller.dial.call')}</span><span class="mark"
							>{#if m.colleague}<PresenceMark mark={presenceOf(m.colleague).mark} />{/if}</span
						>
						<span class="m-name">{m.name}</span>
						<span class="m-number">{formatPhone(m.number)}</span>
						{#if column && i === 0}<kbd aria-hidden="true">{t('caller.key.enter')}</kbd>{/if}
					</button>
				{/each}
			{:else}
				{#if offer}
					<button type="button" class="match clip" onclick={() => callOffer(offer)}>
						<span class="sr-only">{t('caller.dial.call')}</span><span class="mark"></span>
						<span class="m-name">{formatPhone(offer)}</span>
						<span class="m-number">{t('mobile.dial.smart_paste_label')}</span>
					</button>
				{/if}
				{#if redial}
					<button type="button" class="match redial" onclick={() => void ui.dial(redial.callback)}>
						<span class="sr-only">{t('caller.dial.call')}</span><span class="mark"
							><Glyph name="redial" size={18} /></span
						>
						<span class="m-name">{redial.name || formatPhone(redial.callback)}</span>
						<span class="m-number">{redial.name ? formatPhone(redial.callback) : ''}</span>
					</button>
				{/if}
				{#if pasteWord && !offer}
					<!-- A row as wide as the others: it is how a phone without a keyboard puts a number on the pad -->
					<button type="button" class="match paste" onclick={() => void pasteNow()}
						><span class="mark"></span><span class="m-name">{t('mobile.dial.paste')}</span></button
					>
				{/if}
			{/if}
		</div>
		<Keypad
			label={t('caller.dial.keys')}
			dense={column}
			pressed={ui.pressed}
			onkey={(k) => ui.type(k)}
			edit={{
				plus: !ui.number,
				erase: !!ui.number,
				onplus: () => ui.type('+'),
				onerase: () => ui.erase()
			}}
		/>
		<CallButton
			text={t('caller.dial.call')}
			label={callLabel}
			dense={column}
			disabled={!ready || ringing || (letters && !best) || (!ui.number && !redial)}
			onclick={call}
		/>
	{/if}
</section>

<style>
	.np-dial {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: stretch;
		padding: 0 var(--np-space-5) var(--np-space-4);
	}
	.column {
		height: 100%;
		padding: var(--np-space-4) var(--np-space-5);
	}
	.tones {
		justify-content: center;
		gap: var(--np-space-4);
	}
	.top {
		display: flex;
		flex: none;
		align-items: center;
		justify-content: space-between;
		height: 48px;
		margin-inline-start: calc(var(--np-space-2) * -1);
	}
	.note {
		position: absolute;
		inset-inline: var(--np-space-5);
		top: var(--np-space-4);
		margin: 0;
		color: var(--np-ink-2);
		text-align: center;
	}
	.readout {
		min-height: var(--np-line-4);
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: 0.04em;
		text-align: center;
	}
	.assist {
		display: flex;
		flex: none;
		flex-direction: column;
		height: 132px;
		margin: var(--np-space-1) 0 var(--np-space-2);
	}
	.column .assist {
		height: 132px;
	}
	/* Call from and Number shown take two rows in the column: two matches */
	.column.choosing .assist {
		height: 88px;
	}
	/* Why the last call failed: in place, until the next key, call or click */
	.failed {
		display: flex;
		align-items: center;
		min-height: var(--np-touch);
		margin: 0;
		padding: 0 var(--np-space-3);
		color: var(--np-ink);
		font-weight: 500;
	}
	.match {
		display: grid;
		grid-template-columns: 16px minmax(0, 1fr) auto auto;
		align-items: center;
		gap: var(--np-space-3);
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.match.best {
		background: var(--np-fill);
	}
	.mark {
		display: grid;
		place-items: center;
		color: var(--np-ink-2);
	}
	.m-name {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		unicode-bidi: plaintext;
	}
	.redial .m-name,
	.clip .m-name,
	.paste .m-name {
		font-weight: 400;
	}
	.m-number {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
		white-space: nowrap;
	}
	kbd {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		height: 20px;
		padding: 0 5px;
		border: 1px solid var(--np-line-strong);
		border-bottom-width: 2px;
		border-radius: 5px;
		background: var(--np-bg);
		color: var(--np-ink-2);
		font: 500 var(--np-size-1) / 1 var(--np-font-text);
	}
	.match:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.match:not(.best):hover {
			background: var(--np-hover);
		}
	}
	@media (max-width: 359px) {
		.np-dial {
			padding-inline: var(--np-space-3);
		}
		.np-dial :global(.np-keypad) {
			column-gap: var(--np-space-4);
		}
	}
	/*
	 * Phones up to 900 px high (390 by 844, with the console's area bar under
	 * the tabs for people who manage): two matches instead of three, so the
	 * Call button stays above the tab bars without scrolling
	 */
	@media (max-height: 900px) and (max-width: 719px) {
		.assist {
			height: 92px;
			overflow: hidden;
		}
		/* Call from takes the room of a match */
		.choosing .assist {
			height: 48px;
		}
		/* A strip above the screen takes room: one match, and the keys of the desktop's dial pad */
		:global(.np-app.has-strip) .assist {
			height: 44px;
		}
		:global(.np-app.has-strip) .np-dial {
			--np-key: 64px;
		}
		:global(.np-app.has-strip) .np-dial :global(.np-keypad) {
			gap: 8px 32px;
		}
	}
</style>
