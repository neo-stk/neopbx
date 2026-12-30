/** A company's website with a widget on it, and a visitor's browser there, for the live chat specs */
import http from 'node:http';
import type net from 'node:net';
import type { Browser, Page } from '@playwright/test';

const server = (process.env.NEOPBX_URL ?? '').replace(/\/$/, '');

export interface Website {
	origin: string;
	close: () => Promise<void>;
}

/** A website: one page with the embed tag of a widget, on its own port of localhost */
export async function website(key: () => string): Promise<Website> {
	const s = http.createServer((req, res) => {
		res.setHeader('Content-Type', 'text/html; charset=utf-8');
		res.end(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Backup for small offices</title>
<style>* { all: unset; } body { display: block; font: 40px serif; color: red; }</style></head>
<body><main><h1>Fernhill IT backup</h1></main>
<script src="${server}/widget/v1/widget.js" data-neopbx-widget="${key()}" async></script></body></html>`);
	});
	await new Promise<void>((done) => s.listen(0, '127.0.0.1', done));
	const { port } = s.address() as net.AddressInfo;
	return { origin: `http://localhost:${port}`, close: () => new Promise((done) => s.close(() => done())) };
}

/** A visitor's browser on the website, with the widget's shadow root open for the test */
export async function visitorPage(
	browser: Browser,
	url: string,
	locale = 'en-GB',
	before?: (page: Page) => void
): Promise<Page> {
	const ctx = await browser.newContext({ locale });
	await ctx.addInitScript(() => {
		const attach = Element.prototype.attachShadow;
		Element.prototype.attachShadow = function (init: ShadowRootInit) {
			return attach.call(this, { ...init, mode: 'open' });
		};
	});
	const page = await ctx.newPage();
	before?.(page);
	await page.goto(url);
	return page;
}
