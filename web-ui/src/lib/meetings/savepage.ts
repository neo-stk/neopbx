/** Saves the shared page with everything drawn on it as a picture on this device. */
import type { Shown } from '#lib/api/meetings.ts';
import { PAGE_WIDTH, colorOf, pathOf, widthOf } from './drawing.ts';

const WIDE = 1920;

export async function savePage(shown: Shown, picture: string, height: number, board: string): Promise<void> {
	const canvas = document.createElement('canvas');
	canvas.width = WIDE;
	canvas.height = Math.round((height / PAGE_WIDTH) * WIDE);
	const c = canvas.getContext('2d');
	if (!c) throw new Error();
	c.fillStyle = '#fff';
	c.fillRect(0, 0, canvas.width, canvas.height);
	if (picture) {
		const img = new Image();
		img.src = picture;
		await img.decode();
		c.drawImage(img, 0, 0, canvas.width, canvas.height);
	}
	c.scale(WIDE / PAGE_WIDTH, WIDE / PAGE_WIDTH);
	c.lineCap = c.lineJoin = 'round';
	for (const s of shown.strokes) {
		c.strokeStyle = colorOf(s);
		c.lineWidth = widthOf(s);
		c.stroke(new Path2D(pathOf(s.points)));
	}
	const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/png'));
	if (!blob) throw new Error();
	const a = document.createElement('a');
	a.href = URL.createObjectURL(blob);
	const name = shown.name.replace(/\.[^.]*$/, '') || board;
	a.download = shown.pages > 1 ? `${name}-${shown.page}.png` : `${name}.png`;
	a.click();
	// The browser reads it after the click
	setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
}
