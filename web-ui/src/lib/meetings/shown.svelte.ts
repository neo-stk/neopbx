/**
 * What the meeting looks at together: a document's page or a whiteboard,
 * and the lines on it. The room says what changed; a line comes with that
 * message, everything else is read again.
 */
import type { Shape, Shown, ShownAnswer, Stroke } from '#lib/api/meetings.ts';
import type { Update } from './room.ts';

export interface ShownDeps {
	read(): Promise<ShownAnswer>;
	board(): Promise<ShownAnswer>;
	file(file: File): Promise<ShownAnswer>;
	end(id: string): Promise<ShownAnswer>;
	turn(id: string, page: number): Promise<ShownAnswer>;
	draw(id: string, page: number, shape: Shape): Promise<Stroke>;
	/** Takes a line off, or without one all of the page */
	erase(id: string, stroke?: string): Promise<ShownAnswer>;
	/** The picture of a page */
	picture(id: string, page: number): Promise<Blob>;
}

export class SharedView {
	now = $state.raw<Shown | null>(null);
	/** Whether the server can show PDFs, besides pictures */
	pdf = $state(false);
	/** The page's picture as an address in this browser, '' until it is there */
	picture = $state('');
	pictureFailed = $state(false);

	private deps: ShownDeps;
	private reading = false;
	private again = false;
	/** Counts this person's steps, so that an older answer does not take one back */
	private turnOf = 0;
	/** Counts what the room said */
	private heard = 0;
	private pictureOf = '';
	private sent = 0;
	/** The lines on their way to the server, by the id they have until it answers */
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	private sending = new Map<string, Promise<Stroke>>();

	constructor(deps: ShownDeps) {
		this.deps = deps;
	}

	/** Reads what is shown; what the room says meanwhile is read once more after it */
	async refresh(): Promise<void> {
		if (this.reading) {
			this.again = true;
			return;
		}
		this.reading = true;
		try {
			do {
				this.again = false;
				const mine = this.turnOf;
				const got = await this.deps.read();
				if (mine === this.turnOf) this.take(got);
				else this.again = true;
			} while (this.again);
		} catch {
			// The next message or look brings it
		} finally {
			this.reading = false;
		}
	}

	private take(got: ShownAnswer) {
		this.pdf = got.pdf;
		const was = this.now;
		// Lines still on their way to the server stay
		const mine = was && got.shown && was.id === got.shown.id && was.page === got.shown.page;
		const waiting = mine ? was.strokes.filter((s) => s.id.startsWith('new-')) : [];
		this.now = got.shown && { ...got.shown, strokes: [...got.shown.strokes, ...waiting] };
		void this.load();
	}

	private async act(fn: () => Promise<ShownAnswer>): Promise<void> {
		const mine = ++this.turnOf;
		const heard = this.heard;
		try {
			const got = await fn();
			if (mine === this.turnOf) this.take(got);
			// The answer may be older than what the room said, or than a later step
			if (mine !== this.turnOf || heard !== this.heard) void this.refresh();
		} catch (err) {
			void this.refresh();
			throw err;
		}
	}

	/** Loads the page's picture when it is another one */
	private async load(): Promise<void> {
		const s = this.now;
		const want = s?.kind === 'document' ? `${s.id}/${s.page}` : '';
		if (want === this.pictureOf) return;
		this.pictureOf = want;
		this.drop();
		if (!s || !want) return;
		try {
			const blob = await this.deps.picture(s.id, s.page);
			if (this.pictureOf === want) this.picture = URL.createObjectURL(blob);
		} catch {
			// Only the page of now has a picture: it may have been turned meanwhile
			await this.refresh();
			if (this.pictureOf === want) this.pictureFailed = true;
		}
	}

	/** Loads a page again that did not come */
	retry() {
		this.pictureOf = '';
		return this.load();
	}

	private drop() {
		if (this.picture) URL.revokeObjectURL(this.picture);
		this.picture = '';
		this.pictureFailed = false;
	}

	/** What the room says */
	update(u: Update) {
		this.heard++;
		const s = this.now;
		if (u.kind === 'shown' || !s || u.shown !== s.id) return void this.refresh();
		if (this.reading) this.again = true;
		if (u.kind === 'erased') this.strokes((l) => l.filter((x) => x.id !== u.erased));
		if (u.kind === 'stroke' && u.stroke && u.page === s.page) {
			const line = u.stroke;
			this.strokes((l) => (l.some((x) => x.id === line.id) ? l : [...l, { ...line, mine: false }]));
		}
	}

	private strokes(fn: (l: Stroke[]) => Stroke[]) {
		if (this.now) this.now = { ...this.now, strokes: fn(this.now.strokes) };
	}

	showBoard = () => this.act(() => this.deps.board());
	showFile = (file: File) => this.act(() => this.deps.file(file));
	end = () => this.on((s) => this.act(() => this.deps.end(s.id)));
	turn = (page: number) => this.on((s) => this.act(() => this.deps.turn(s.id, page)));
	clear = () => this.on((s) => this.act(() => this.deps.erase(s.id)));

	/** Draws a line: it shows at once and goes again when the server does not take it */
	draw = (shape: Shape) =>
		this.on(async (s) => {
			const id = `new-${++this.sent}`;
			this.strokes((l) => [...l, { id, mine: true, ...shape }]);
			const answer = this.deps.draw(s.id, s.page, shape);
			this.sending.set(id, answer);
			try {
				const kept = await answer;
				this.strokes((l) =>
					// The room's message may have brought it already
					l.filter((x) => x.id !== kept.id).map((x) => (x.id === id ? kept : x))
				);
			} catch (err) {
				this.strokes((l) => l.filter((x) => x.id !== id));
				throw err;
			} finally {
				this.sending.delete(id);
			}
		});

	/** Takes a line off, if this person may */
	erase = (stroke: Stroke) =>
		this.on(async (s) => {
			if (!stroke.mine && !s.may_turn) return;
			this.strokes((l) => l.filter((x) => x.id !== stroke.id));
			// One that is still on its way goes once the server has it; draw says when it was refused
			const sending = this.sending.get(stroke.id);
			const id = sending ? (await sending.catch(() => null))?.id : stroke.id;
			if (id) await this.act(() => this.deps.erase(s.id, id));
		});

	/** Takes this person's last line off */
	undo = () =>
		this.on(async (s) => {
			const last = s.strokes.findLast((x) => x.mine);
			if (last) await this.erase(last);
		});

	private async on(fn: (s: Shown) => Promise<void>): Promise<void> {
		if (this.now) await fn(this.now);
	}

	/** Lets go of the picture */
	close() {
		this.pictureOf = '';
		this.drop();
		this.now = null;
	}
}
