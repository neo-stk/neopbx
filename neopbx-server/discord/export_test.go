package discord

import (
	"context"
	"time"
)

// FramesNotDecrypted counts the frames from the channel that the link's
// DAVE sessions could not decrypt.
func FramesNotDecrypted(l *Link) uint64 { return l.dave.notDecrypted.Load() }

// Flow sums up, per speaker, what happened to their frames on the way to
// the callers.
func Flow(l *Link) string { return l.dave.flow.String() }

// FromPhone counts the 20 ms frames the link took from Asterisk.
func FromPhone(l *Link) int64 { return l.stats.fromPhone.Load() }

// SlowUplink makes the link's uplink take d longer per frame, as on a
// busy server.
func SlowUplink(l *Link, d time.Duration) { l.uplinkWork.Store(int64(d)) }

// PhoneDropped counts the callers' frames the uplink dropped to keep up.
func PhoneDropped(l *Link) int64 { return l.stats.phoneDropped.Load() }

// JoinAgain makes the link's bot join the link's channel again, as the
// link does to repair its connection, and gives up after d.
func JoinAgain(l *Link, d time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	vc, err := l.bot.joinVoice(ctx, l.guild, l.channel, l.dave)
	if vc != nil {
		vc.close()
	}
	return err
}

// ResyncDAVE makes the link ask Discord to add the bot to the DAVE group
// again, as its guard does when the encryption fell out of step.
func ResyncDAVE(l *Link) {
	d := l.vc.Load().dave
	d.mu.Lock()
	tid, version := d.lastTID, d.version
	d.mu.Unlock()
	d.resync(tid, version)
}

// How long the guard waits for a session that is not ready.
const (
	DaveFirstReadyWait = daveFirstReadyWait
	DaveReadyWait      = daveReadyWait
)
