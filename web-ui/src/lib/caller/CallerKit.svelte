<!--
  The caller's components in the component kit (/kit), in every state,
  with plain props: keys and the typed number at each size step, the
  controls with their on-states, the call and answer buttons, the call
  screen in a call, on hold, with a second call, two calls, weak,
  reconnecting and moved, the incoming call as a screen and as a panel,
  the mini window, the rows, the sheet as a bottom sheet and a popover,
  and the parts the several devices and call quality parts connect
  (docs/caller-design.md). Sample text is developer text, not translated.
-->
<script lang="ts">
	import Avatar from './Avatar.svelte';
	import Btn from './Btn.svelte';
	import CallButton from './CallButton.svelte';
	import CallPanel from './CallPanel.svelte';
	import Chips from './Chips.svelte';
	import Control from './Control.svelte';
	import DeskCallStrip from './DeskCallStrip.svelte';
	import Glyph, { GLYPH_NAMES } from './Glyph.svelte';
	import Hangup from './Hangup.svelte';
	import IncomingPanel from './IncomingPanel.svelte';
	import Keypad from './Keypad.svelte';
	import LineRow from './LineRow.svelte';
	import MiniCall from './MiniCall.svelte';
	import MoveCallSheet from './MoveCallSheet.svelte';
	import Option from './Option.svelte';
	import Pill from './Pill.svelte';
	import PresenceMark from './PresenceMark.svelte';
	import QualityBars from './QualityBars.svelte';
	import ReturnStrip from './ReturnStrip.svelte';
	import RoundAction from './RoundAction.svelte';
	import Row from './Row.svelte';
	import Rows from './Rows.svelte';
	import Sheet from './Sheet.svelte';
	import StateScreen from './StateScreen.svelte';
	import TypedNumber from './TypedNumber.svelte';
	import type { CallFeatures, CallView, RingingView } from './types.ts';

	const S = {
		caller: 'Caller (Quiet)',
		name: 'Nordlicht Bäckerei',
		second: 'Praxis Dr. Albrecht',
		meta: 'Called you from +49 30 23125 417',
		line: 'Incoming on the Support line',
		detail: '+49 30 23125 417',
		mute: 'Mute',
		hold: 'Hold',
		record: 'Record',
		keypad: 'Keypad',
		call: 'Call',
		callLea: 'Call Lea Brandt',
		hangup: 'Hang up',
		answer: 'Answer',
		decline: 'Decline',
		holdAnswer: 'Hold and answer',
		lea: 'Lea Brandt',
		ext: 'Extension 202',
		missed: 'Missed, 030 23125 234',
		time: '09:42',
		available: 'Available',
		busy: 'On a call',
		away: 'Away',
		dnd: 'Do not disturb',
		offline: 'Offline',
		noise: 'Noise suppression',
		move: 'Move this call',
		sheet: 'Transfer Nordlicht Bäckerei',
		open: 'Open the sheet',
		openPopover: 'Open the popover',
		done: 'Done',
		desk: 'desk phone',
		deskPhone: 'Desk phone',
		mobile: 'Mobile app',
		desktop: 'Desktop app',
		deskDetail: 'Extension 200 on your desk',
		here: 'This call is here now',
		all: 'All',
		missedChip: 'Missed',
		empty: 'Type a name or number',
		nothing: 'Nothing typed',
		noCalls: 'No calls yet',
		noCallsText: 'Calls you make and take on any of your devices show up here.',
		weak: 'Weak connection: your network is losing audio',
		ringing: 'Ringing',
		back: 'Back to the call',
		keys: 'Keys',
		state: 'State',
		small: '64 px keys'
	};

	const base: CallView = {
		id: 'k1',
		name: S.name,
		meta: S.meta,
		seconds: 97,
		stateWord: '',
		held: false,
		heldSeconds: null,
		muted: false,
		reconnectingSeconds: null,
		quality: 'good',
		weakText: '',
		recordingSeconds: null,
		talking: true,
		movedTo: null
	};
	const features: CallFeatures = {
		record: true,
		join: true,
		noise: { on: true },
		move: true,
		mini: true,
		tips: true,
		keypad: true
	};
	const ringing: RingingView = { id: 'r1', name: S.second, detail: S.detail, line: S.line };
	const noop = () => undefined;
	const on = {
		mute: noop,
		hold: noop,
		keypad: noop,
		audio: noop,
		transfer: noop,
		add: noop,
		record: noop,
		hangup: noop,
		swap: noop,
		join: noop,
		completeTransfer: noop,
		answerWaiting: noop,
		declineWaiting: noop,
		noise: noop,
		move: noop,
		moveBack: noop,
		mini: noop,
		takeFax: noop
	};

	const STATES: {
		id: string;
		call: CallView;
		parked?: boolean;
		waiting?: boolean;
		transferring?: boolean;
		features?: CallFeatures;
	}[] = [
		{ id: 'in-call', call: { ...base, muted: true, recordingSeconds: 12 } },
		{ id: 'ringing-out', call: { ...base, seconds: null, stateWord: S.ringing, talking: false } },
		{ id: 'on-hold', call: { ...base, held: true, heldSeconds: 42 } },
		{ id: 'second-call-rings', call: base, waiting: true },
		{ id: 'two-calls', call: { ...base, name: S.second, seconds: 23 }, parked: true },
		{ id: 'ask-first', call: { ...base, name: S.lea, seconds: 8 }, parked: true, transferring: true },
		{ id: 'weak', call: { ...base, quality: 'weak', weakText: S.weak } },
		{ id: 'reconnecting', call: { ...base, reconnectingSeconds: 4 } },
		{ id: 'moved', call: { ...base, movedTo: S.desktop } },
		{ id: 'take-fax', call: { ...base, seconds: 6 }, features: { ...features, takeFax: true } },
		{
			id: 'fax-call',
			call: {
				...base,
				name: 'Kanzlei Berger',
				number: '+493023125997',
				fax: { direction: 'in', box: 'Personal', page: 2, pages: 0 }
			}
		},
		{
			id: 'fax-call-out',
			call: {
				...base,
				name: 'Kanzlei Berger',
				number: '+493023125997',
				fax: { direction: 'out', box: 'Office fax', page: 3, pages: 7 }
			}
		}
	];

	let bottomOpen = $state(false);
	let popOpen = $state(false);
	let popAnchor = $state<HTMLElement | null>(null);
	let picked = $state<string | null>('d2');
	let chip = $state<'all' | 'missed'>('all');
	let pressed = $state(false);
</script>

<section class="kit-section np-app np-kit" id="kit-caller">
	<h2>{S.caller}</h2>

	<div class="row">
		{#each GLYPH_NAMES as g (g)}<span class="glyph" title={g}><Glyph name={g} /></span>{/each}
	</div>

	<div class="row">
		<div class="cell">
			<Keypad
				label={S.keys}
				pressed="5"
				onkey={noop}
				edit={{ plus: true, erase: false, onplus: noop, onerase: noop }}
			/>
		</div>
		<div class="cell"><Keypad label={S.small} small onkey={noop} /></div>
		<div class="cell narrow">
			<TypedNumber value="" placeholder={S.empty} emptyLabel={S.nothing} />
			<TypedNumber value="03023125" placeholder={S.empty} emptyLabel={S.nothing} />
			<TypedNumber value="03023125417" placeholder={S.empty} emptyLabel={S.nothing} />
			<TypedNumber value="+4930231254170099" placeholder={S.empty} emptyLabel={S.nothing} />
			<CallButton text={S.call} label={S.callLea} onclick={noop} />
			<CallButton text={S.call} label={S.call} disabled onclick={noop} />
		</div>
	</div>

	<div class="row">
		<Control
			label={S.mute}
			glyph="mic"
			onclick={() => (pressed = !pressed)}
			{pressed}
			tip={{ id: 'kit-tip-m', key: 'M' }}
		/>
		<Control label={S.mute} glyph="mic_off" pressed onclick={noop} />
		<Control label={S.hold} glyph="pause" pressed={false} onclick={noop} />
		<Control label={S.record} glyph="record" pressed recording="00:12" onclick={noop} />
		<Control label={S.keypad} glyph="dialpad" disabled onclick={noop} />
		<RoundAction tone="red" glyph="end" label={S.decline} onclick={noop} />
		<RoundAction tone="lime" glyph="call" label={S.answer} onclick={noop} />
		<Pill tone="red" glyph="end" label={S.decline} onclick={noop} />
		<Pill tone="lime" glyph="call" label={S.holdAnswer} onclick={noop} />
		<QualityBars level="good" />
		<QualityBars level="weak" />
	</div>
	<div class="cell narrow"><Hangup label={S.hangup} onclick={noop} /></div>

	<div class="row">
		<PresenceMark mark="available" label={S.available} />
		<PresenceMark mark="busy" label={S.busy} />
		<PresenceMark mark="away" label={S.away} />
		<PresenceMark mark="dnd" label={S.dnd} />
		<PresenceMark mark="offline" label={S.offline} />
		<Avatar name={S.lea} size="s" />
		<Avatar name={S.lea} />
		<Avatar name={S.lea} size="m" />
		<Avatar name={S.name} size="l" ring />
	</div>

	<div class="row">
		<div class="cell wide">
			<Chips
				label={S.state}
				options={[
					{ value: 'all', label: S.all },
					{ value: 'missed', label: S.missedChip }
				]}
				value={chip}
				onchange={(v) => (chip = v)}
			/>
			<Rows label={S.time}>
				<Row title={S.lea} detail={S.ext} onclick={noop}>
					{#snippet start()}<Avatar name={S.lea} />{/snippet}
					{#snippet end()}<PresenceMark mark="busy" label={S.busy} />{/snippet}
				</Row>
				<Row title={S.second} detail={S.missed} strong selected onclick={noop}>
					{#snippet start()}<Glyph name="missed" />{/snippet}
					{#snippet end()}{S.time}{/snippet}
				</Row>
			</Rows>
			<LineRow label={S.noise} glyph="noise" checked onclick={noop} />
			<LineRow label={S.noise} glyph="noise" checked={false} onclick={noop} />
			<LineRow label={S.move} glyph="move" haspopup onclick={noop} />
			<ReturnStrip name={S.name} time="01:37" onclick={noop} />
			<DeskCallStrip device={S.desk} name={S.name} ontake={noop} />
			<DeskCallStrip device={S.desk} name={S.name} busy ontake={noop} />
		</div>
		<div class="cell wide">
			<Btn variant="primary" onclick={() => (bottomOpen = true)}>{S.open}</Btn>
			<Btn bind:element={popAnchor} onclick={() => (popOpen = true)}>{S.openPopover}</Btn>
			<StateScreen glyph="history" title={S.noCalls} text={S.noCallsText} />
		</div>
	</div>

	<div class="row calls">
		{#each STATES as s (s.id)}
			<div class="frame phone" data-state={s.id}>
				<CallPanel
					call={{ ...s.call, id: s.id }}
					features={s.features ?? features}
					parked={s.parked ? { id: 'p', name: S.name, heldSeconds: 42 } : null}
					waiting={s.waiting ? ringing : null}
					transferring={s.transferring}
					here="phone"
					{on}
				/>
			</div>
		{/each}
		<div class="frame phone">
			<IncomingPanel
				call={ringing}
				autofocus={false}
				onanswer={noop}
				ondecline={noop}
				onvoicemail={noop}
				onreply={noop}
			/>
		</div>
		<div class="frame column">
			<IncomingPanel
				call={ringing}
				panel
				othersUp
				autofocus={false}
				onanswer={noop}
				ondecline={noop}
				onvoicemail={noop}
				onreply={noop}
			/>
		</div>
		<div class="frame column np-live-col">
			<CallPanel call={{ ...base, id: 'column' }} {features} column {on} />
		</div>
	</div>

	<div class="row">
		<div class="frame mini">
			<MiniCall call={{ ...base, id: 'm1' }} ringing={null} on={{ ...on, answer: noop, decline: noop }} />
		</div>
		<div class="frame mini">
			<MiniCall
				call={{ ...base, id: 'm2', held: true, heldSeconds: 42 }}
				ringing={null}
				parkedName={S.second}
				on={{ ...on, answer: noop, decline: noop }}
			/>
		</div>
		<div class="frame mini">
			<MiniCall call={null} {ringing} on={{ ...on, answer: noop, decline: noop }} />
		</div>
		<div class="frame mini">
			<MiniCall
				call={{ ...base, id: 'm4', reconnectingSeconds: 4 }}
				ringing={null}
				on={{ ...on, answer: noop, decline: noop }}
			/>
		</div>
	</div>

	<Sheet open={bottomOpen} title={S.sheet} mode="bottom" onclose={() => (bottomOpen = false)}>
		<MoveCallSheet
			devices={[
				{ id: 'd1', name: S.deskPhone, kind: 'desk', detail: S.deskDetail, current: false },
				{ id: 'd2', name: S.mobile, kind: 'mobile', detail: S.here, current: false },
				{ id: 'd3', name: S.desktop, kind: 'desktop', detail: S.here, current: true }
			]}
			{picked}
			onpick={(id) => (picked = id)}
		/>
		{#snippet foot()}<Btn variant="primary" onclick={() => (bottomOpen = false)}>{S.done}</Btn>{/snippet}
	</Sheet>
	<Sheet open={popOpen} title={S.sheet} mode="popover" anchor={popAnchor} onclose={() => (popOpen = false)}>
		<Rows role="radiogroup" name={S.state}>
			<Option title={S.available} checked onpick={noop}
				>{#snippet start()}<PresenceMark mark="available" />{/snippet}</Option
			>
			<Option title={S.dnd} checked={false} unavailable onpick={noop}
				>{#snippet start()}<PresenceMark mark="dnd" />{/snippet}</Option
			>
		</Rows>
		{#snippet foot()}<Btn variant="primary" onclick={() => (popOpen = false)}>{S.done}</Btn>{/snippet}
	</Sheet>
</section>

<style>
	.np-kit {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-5);
		padding: var(--np-space-4);
		border: 1px solid var(--np-line);
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--np-space-4);
	}
	.cell {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-3);
	}
	.narrow {
		width: 320px;
	}
	.wide {
		width: min(420px, 100%);
	}
	.glyph {
		color: var(--np-ink-2);
	}
	.frame {
		position: relative;
		overflow: hidden;
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-l);
		background: var(--np-bg);
	}
	.phone {
		width: 390px;
		max-width: 100%;
		height: 760px;
	}
	.column {
		width: 364px;
		max-width: 100%;
		height: 700px;
	}
	.mini {
		width: 320px;
		height: 120px;
		box-shadow: var(--np-shadow);
	}
</style>
