/*! NeoPBX live chat widget, the call. AGPL-3.0. docs/live-chat.md */
(function () {
	'use strict';

	// One audio call from the browser to the widget's destination, over the
	// guest socket with a one-time grant. A small SIP client: it sends one
	// INVITE to "call", answers what Asterisk asks inside the call (BYE,
	// OPTIONS, a refresh), and ends with BYE or CANCEL. No registration, no
	// credentials: the grant opened the socket, and the server lets
	// nothing else through.
	//
	// The server keeps the call for a few seconds when the socket is gone.
	// o.back() gets a new grant for the same call. After a change of the
	// network this script goes on with it and offers its sound anew. After
	// the page was loaded again the new page starts with o.saved, which
	// save() gave the old one. It has new keys, and Asterisk keeps those of a
	// call that has its sound: so it calls anew on the grant, and the
	// server puts it in the old one's place. A call that still rings waits
	// for its answer.

	// How long to try to get back, in milliseconds: as long as the server waits.
	var AWAY = 10000;

	function rand(n) {
		var a = new Uint8Array(n), s = '', abc = 'abcdefghijklmnopqrstuvwxyz0123456789';
		crypto.getRandomValues(a);
		for (var i = 0; i < n; i++) s += abc[a[i] % abc.length];
		return s;
	}

	function bytes(s) {
		return new TextEncoder().encode(s).length;
	}

	// parse reads a SIP message into its first line, headers (lower case
	// names, the compact forms expanded) and body.
	var COMPACT = { f: 'from', t: 'to', i: 'call-id', v: 'via', m: 'contact', l: 'content-length', c: 'content-type' };
	function parse(text) {
		var cut = text.indexOf('\r\n\r\n');
		var head = cut < 0 ? text : text.slice(0, cut);
		var body = cut < 0 ? '' : text.slice(cut + 4);
		var lines = head.split('\r\n');
		var msg = { first: lines[0], headers: {}, body: body };
		for (var i = 1; i < lines.length; i++) {
			var at = lines[i].indexOf(':');
			if (at < 0) continue;
			var name = lines[i].slice(0, at).trim().toLowerCase();
			name = COMPACT[name] || name;
			(msg.headers[name] = msg.headers[name] || []).push(lines[i].slice(at + 1).trim());
		}
		var m = /^SIP\/2\.0 (\d{3})/.exec(msg.first);
		if (m) msg.status = +m[1];
		else msg.method = msg.first.split(' ')[0];
		return msg;
	}

	function h(msg, name) {
		var v = msg.headers[name];
		return v ? v[0] : '';
	}

	function uriOf(contact) {
		var m = /<([^>]+)>/.exec(contact);
		return m ? m[1] : contact.split(';')[0];
	}

	function start(o) {
		var was = o.saved, g = o.grant || was.grant, host = new URL(o.base).hostname, user = g.user;
		var callID = was ? was.callID : rand(20), tag = was ? was.tag : rand(10), branch = was ? was.branch : 'z9hG4bK' + rand(12), via = was ? was.via : rand(10) + '.invalid';
		var from = '<sip:' + user + '@' + host + '>;tag=' + tag;
		var target = 'sip:' + g.target + '@' + host;
		var toHeader = was ? was.to : '<' + target + '>';
		var remote = was ? was.remote : target, cseq = was ? was.cseq : 1, state = 'new', ws = null, pc = null, mic = null, audio = null, done = false, muted = !!(was && was.muted), answered = !!(was && was.answered);
		// invited: the INVITE is out. renew: the sound needs a new offer.
		// offer: that offer while it waits for its answer. lost: since when
		// the socket is gone.
		var invited = !!was, renew = !!was, offer = null, lost = 0, pause = 0, wait = 0, stuck = null;

		function emit(s) {
			if (state === s) return;
			state = s;
			try { o.onstate(s); } catch (e) { /* the page's handler */ }
		}

		function send(text) {
			if (ws && ws.readyState === 1) ws.send(text);
		}

		function request(method, uri, num, extra, sdp, br) {
			var lines = [method + ' ' + uri + ' SIP/2.0', 'Via: SIP/2.0/WSS ' + via + ';branch=' + (br || 'z9hG4bK' + rand(12)),
				'Max-Forwards: 70', 'From: ' + from, 'To: ' + toHeader, 'Call-ID: ' + callID, 'CSeq: ' + num + ' ' + method];
			lines = lines.concat(extra || []);
			if (sdp) lines.push('Content-Type: application/sdp');
			lines.push('Content-Length: ' + (sdp ? bytes(sdp) : 0));
			send(lines.join('\r\n') + '\r\n\r\n' + (sdp || ''));
		}

		function reply(req, code, reason, sdp) {
			var lines = ['SIP/2.0 ' + code + ' ' + reason];
			(req.headers.via || []).forEach(function (v) { lines.push('Via: ' + v); });
			lines.push('From: ' + h(req, 'from'), 'To: ' + h(req, 'to'), 'Call-ID: ' + h(req, 'call-id'), 'CSeq: ' + h(req, 'cseq'));
			if (sdp) lines.push(contact(), 'Content-Type: application/sdp');
			lines.push('Content-Length: ' + (sdp ? bytes(sdp) : 0));
			send(lines.join('\r\n') + '\r\n\r\n' + (sdp || ''));
		}

		function contact() {
			return 'Contact: <sip:' + user + '@' + via + ';transport=ws>';
		}

		// invite calls; the number is the same for every guest.
		function invite() {
			invited = true;
			request('INVITE', target, 1, [contact(), 'Allow: INVITE, ACK, CANCEL, BYE, OPTIONS, UPDATE'], pc.localDescription.sdp, branch);
		}

		// anew takes the call over from the page before.
		function anew() {
			callID = rand(20);
			tag = rand(10);
			branch = 'z9hG4bK' + rand(12);
			from = '<sip:' + user + '@' + host + '>;tag=' + tag;
			toHeader = '<' + target + '>';
			remote = target;
			cseq = 1;
			answered = renew = false;
			was = null;
			pc.createOffer().then(function (d) {
				return pc.setLocalDescription(d);
			}).then(gathered).then(function () {
				if (!done) invite();
			}).catch(function () { finish('failed'); });
		}

		function finish(s) {
			if (done) return;
			done = true;
			clearTimeout(stuck);
			window.removeEventListener('offline', moved);
			window.removeEventListener('online', moved);
			if (mic) mic.getTracks().forEach(function (t) { t.stop(); });
			if (pc) pc.close();
			if (audio) audio.srcObject = null;
			setTimeout(function () { if (ws) ws.close(); }, 500);
			emit(s);
		}

		function hush() {
			if (mic) mic.getAudioTracks().forEach(function (t) { t.enabled = !muted; });
		}

		// gathered waits for the browser's addresses in the offer. A new offer
		// has none at first, though the state is still that of the last one.
		function gathered() {
			return new Promise(function (resolve) {
				function look() {
					if (pc.iceGatheringState !== 'complete' || !/a=candidate/.test(pc.localDescription.sdp)) return;
					clearTimeout(t);
					resolve();
				}
				var t = setTimeout(resolve, 2000);
				pc.addEventListener('icegatheringstatechange', look);
				look();
			});
		}

		function answerSDP(sdp) {
			if (!sdp || renew || pc.signalingState !== 'have-local-offer') return Promise.resolve();
			return pc.setRemoteDescription({ type: 'answer', sdp: sdp });
		}

		// again offers the sound anew inside the call: over the network the
		// browser has now, or from a page that was loaded again.
		function again() {
			if (done || offer || !answered || !ws || ws.readyState !== 1) return;
			var mine = offer = { cseq: ++cseq, branch: 'z9hG4bK' + rand(12), uri: remote };
			renew = false;
			was = null;
			emit('reconnecting');
			pc.createOffer({ iceRestart: true }).then(function (d) {
				return pc.setLocalDescription(d);
			}).then(gathered).then(function () {
				if (done || offer !== mine) return;
				request('INVITE', mine.uri, mine.cseq, [contact()], pc.localDescription.sdp, mine.branch);
				// No answer: the socket is gone, though the browser has not
				// noticed yet.
				clearTimeout(stuck);
				stuck = setTimeout(function () { if (offer === mine) drop(); }, 4000);
			}).catch(function () { if (offer === mine) giveUp(); });
		}

		// giveUp ends a call whose sound does not come back.
		function giveUp() {
			request('BYE', remote, ++cseq);
			finish('failed');
		}

		// answerAgain reads the answer to an offer inside the call.
		function answerAgain(msg) {
			if (msg.status < 200) return;
			var mine = offer;
			if (msg.status < 300) request('ACK', remote, mine.cseq);
			else request('ACK', mine.uri, mine.cseq, null, null, mine.branch);
			clearTimeout(stuck);
			if (msg.status === 491) {
				// Both sides asked at once: a moment later once more.
				setTimeout(function () { offer = null; pc.setLocalDescription({ type: 'rollback' }).then(again); }, 500 + Math.random() * 1500);
				return;
			}
			offer = null;
			if (msg.status >= 300) return msg.status === 481 ? finish('ended') : giveUp();
			pc.setRemoteDescription({ type: 'answer', sdp: msg.body }).then(function () {
				if (renew) again();
				else emit('connected');
			}, giveUp);
		}

		function onMessage(text) {
			if (typeof text !== 'string' || !text.trim()) return;
			var msg = parse(text);
			if (h(msg, 'call-id') && h(msg, 'call-id') !== callID) {
				// The dialog of the page before, which ends.
				if (msg.method && msg.method !== 'ACK') reply(msg, 200, 'OK');
				return;
			}
			if (msg.status) {
				var method = h(msg, 'cseq').split(' ')[1];
				if (method !== 'INVITE') return;
				var num = +h(msg, 'cseq').split(' ')[0];
				if (num !== 1) {
					if (offer && num === offer.cseq) answerAgain(msg);
					else if (msg.status >= 200 && msg.status < 300) request('ACK', remote, num);
					return;
				}
				if (msg.status < 200) {
					if (msg.status === 180 || msg.status === 183) emit('ringing');
					answerSDP(msg.body);
					return;
				}
				toHeader = h(msg, 'to');
				if (msg.status < 300) {
					answered = true;
					if (h(msg, 'contact')) remote = uriOf(h(msg, 'contact'));
					request('ACK', remote, 1);
					if (done) {
						request('BYE', remote, ++cseq);
						return;
					}
					if (renew) return again();
					if (offer || state === 'connected') return;
					answerSDP(msg.body).then(function () { emit('connected'); }, function () {
						request('BYE', remote, ++cseq);
						finish('failed');
					});
					return;
				}
				request('ACK', target, 1, null, null, branch);
				finish(msg.status === 487 ? 'ended' : 'failed');
				return;
			}
			if (msg.method === 'BYE') {
				reply(msg, 200, 'OK');
				finish('ended');
			} else if (msg.method === 'OPTIONS' || msg.method === 'UPDATE') {
				reply(msg, 200, 'OK');
			} else if (msg.method === 'INVITE') {
				if (offer) return reply(msg, 491, 'Request Pending');
				// A refresh inside the call, with or without a new offer.
				var p = msg.body ? pc.setRemoteDescription({ type: 'offer', sdp: msg.body }).then(function () {
					return pc.createAnswer();
				}).then(function (a) { return pc.setLocalDescription(a); }) : Promise.resolve();
				p.then(function () { reply(msg, 200, 'OK', pc.localDescription.sdp); }, function () { reply(msg, 488, 'Not Acceptable Here'); });
			} else if (msg.method === 'CANCEL' || msg.method === 'ACK') {
				return;
			} else if (msg.method) {
				reply(msg, 405, 'Method Not Allowed');
			}
		}

		// connect opens the socket of a grant.
		function connect(grant) {
			var sock = ws = new WebSocket(o.base.replace(/^http/, 'ws') + grant.socket_path + '?grant=' + encodeURIComponent(grant.token), 'sip');
			sock.onmessage = function (e) { if (sock === ws) onMessage(e.data); };
			sock.onclose = function () { if (sock === ws) drop(); };
			sock.onopen = function () {
				if (done) return sock.close();
				if (sock !== ws) return;
				lost = pause = 0;
				if (invited) return !answered ? emit('ringing') : was ? anew() : again();
				emit('calling');
				invite();
			};
		}

		// drop goes on without the socket: back into the call, or its end.
		function drop() {
			var old = ws;
			ws = null;
			wait = 0;
			if (old) old.close();
			if (done) return;
			if (!invited || !o.back) return finish(state === 'connected' ? 'ended' : 'failed');
			clearTimeout(stuck);
			offer = null;
			renew = true;
			if (!lost) lost = Date.now();
			emit('reconnecting');
			// The offer that got no answer must not stand in the way of the
			// next one.
			var clear = answered && pc.signalingState === 'have-local-offer' ? pc.setLocalDescription({ type: 'rollback' }) : Promise.resolve();
			clear.then(o.back).then(function (grant) {
				if (done) return;
				if (!ws) connect(grant);
			}, function (err) {
				if (done) return;
				// The server says that the call is over, or time is up.
				if (err && err.status || Date.now() - lost > AWAY) return finish('ended');
				// Longer each time: a server that has enough gets some rest.
				pause = pause * 2 || 500;
				wait = setTimeout(function () { if (!done && !ws) drop(); }, pause);
			});
		}

		// The browser lost its network or has one again: the socket of the
		// one before is dead, whatever it says.
		function moved() {
			clearTimeout(wait);
			if (invited && !done && (ws || wait)) drop();
		}

		function watch() {
			var sick = null;
			pc.addEventListener('connectionstatechange', function () {
				clearTimeout(sick);
				var s = pc.connectionState;
				if (s === 'failed' || s === 'disconnected') sick = setTimeout(function () { if (ws) again(); }, s === 'failed' ? 0 : 2000);
			});
			window.addEventListener('offline', moved);
			window.addEventListener('online', moved);
		}

		navigator.mediaDevices.getUserMedia({ audio: true, video: false }).then(function (stream) {
			if (done) {
				stream.getTracks().forEach(function (t) { t.stop(); });
				return;
			}
			mic = stream;
			hush();
			pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle', rtcpMuxPolicy: 'require' });
			stream.getTracks().forEach(function (t) { pc.addTrack(t, stream); });
			audio = new Audio();
			audio.autoplay = true;
			pc.addEventListener('track', function (e) {
				audio.srcObject = e.streams[0] || new MediaStream([e.track]);
				var played = audio.play();
				if (played && played.catch) played.catch(function () { /* autoplay held back until the next click */ });
			});
			if (o.onpeer) o.onpeer(pc, audio);
			watch();
			if (was) return drop();
			return pc.createOffer({ offerToReceiveAudio: true }).then(function (d) {
				return pc.setLocalDescription(d);
			}).then(gathered).then(function () {
				if (!done) connect(g);
			});
		}, function () {
			finish('mic_denied');
		}).catch(function () {
			finish('failed');
		});

		return {
			hangup: function () {
				if (done) return;
				if (answered) request('BYE', remote, ++cseq);
				else if (ws && ws.readyState === 1) request('CANCEL', target, 1, null, null, branch);
				finish('ended');
			},
			mute: function (on) {
				muted = on;
				hush();
			},
			state: function () { return state; },
			// save is what a page that is loaded next needs for the call, or
			// null.
			save: function () {
				if (done || !invited) return null;
				return { grant: { user: user, target: g.target, socket_path: g.socket_path }, callID: callID, tag: tag, branch: branch, via: via,
					to: toHeader, remote: remote, cseq: cseq, answered: answered, muted: muted };
			}
		};
	}

	window.NeoPBXWidgetCall = { start: start, parse: parse };
})();
