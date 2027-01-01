package video

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/flv"
)

// pretend is an encoder that gives two pictures a second, as long as on says so.
func pretend(ctx context.Context, q Quality, helper func() *Far, expects *atomic.Bool, on func() bool) *encoder {
	x := &encoder{q: q, long: longest, helper: helper, expects: expects, log: slog.Default(), out: map[chan []byte]*receiver{}, head: map[byte][]byte{}, wake: make(chan struct{}, 1)}
	how, picture := []byte{0x17, 0, 0, 0, 0, 1}, []byte{0x17, 1, 0, 0, 0, 1}
	if code := flv.FourCC[q.Codec]; code != "" {
		how, picture = append([]byte{0x90}, code+"xxxx"...), append([]byte{0x93}, code+"xxxx"...)
	}
	go func() {
		for at := int64(0); ctx.Err() == nil; at += 20 {
			if on() {
				x.by.Store(helper())
				x.share(newPicture(how))
				x.share(soundTag(0, []byte{0xaf, 0, 1, 2, 3, 4}))
				x.share(newPicture(picture).Moved(at))
			} else {
				x.by.Store(nil)
				x.mu.Lock()
				for ch := range x.out {
					x.drop(ch)
				}
				x.mu.Unlock()
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	return x
}

func newPicture(content []byte) flv.Tag {
	t := soundTag(0, content)
	t[0] = flv.Picture
	return t
}

func TestNewerCodec(t *testing.T) {
	a, b, c := settled, arrival, returns
	settled, arrival, returns = 300*time.Millisecond, 400*time.Millisecond, 900*time.Millisecond
	t.Cleanup(func() { settled, arrival, returns = a, b, c })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var mu sync.Mutex
	var far *Far
	there := func(f *Far) { mu.Lock(); defer mu.Unlock(); far = f }
	helper := func() *Far { mu.Lock(); defer mu.Unlock(); return far }
	var expects atomic.Bool
	expects.Store(true)
	q := Quality{Size: Size{W: 1280, H: 720}, Video: 2000, Codec: flv.HEVC}
	plain := pretend(ctx, q.plain(), func() *Far { return nil }, &expects, func() bool { return true })
	fine := pretend(ctx, q, helper, &expects, func() bool { return helper() != nil })
	computer := func(makes string) *Far {
		return &Far{FarHello: FarHello{Newer: map[string]string{makes: "x"}}, Since: time.Now(), takes: map[uint32]Quality{}}
	}
	pick := func(what string, k *choice, was string, want *encoder, least, most time.Duration) *begun {
		t.Helper()
		at := time.Now()
		b := k.choose(ctx, plain, was)
		if took := time.Since(at); b.x != want || took < least || took > most {
			t.Errorf("%s: %s after %v", what, b.x.q.codec(), took)
		}
		return b
	}
	now := 100 * time.Millisecond

	k := &choice{x: fine}
	pick("no computer comes", k, "", plain, arrival, 2*arrival)
	pick("the next time it does not wait", k, "", plain, 0, now)
	there(computer(flv.AV1))
	pick("the one that came makes something else", &choice{x: fine}, "", plain, arrival, 2*arrival)
	there(computer(flv.HEVC))
	pick("it was H.264 before OpenRegia started again", &choice{x: fine}, flv.H264, plain, 0, now)
	there(nil)
	time.AfterFunc(600*time.Millisecond, func() { there(computer(flv.HEVC)) })
	k = &choice{x: fine}
	pick("it was HEVC, and the computer is about to come", k, flv.HEVC, fine, 500*time.Millisecond, returns)

	time.Sleep(now)
	if k.lost(ctx, fine, plain) {
		t.Error("the computer is there: it was only too slow for the platform")
	}
	there(nil)
	time.Sleep(now)
	if !k.lost(ctx, fine, plain) || k.next == nil || flv.Split(k.next.first[len(flv.Opening):])[0].Codec() != flv.H264 {
		t.Fatal("without the computer the other one has to be ready")
	}
	if k.lost(ctx, plain, plain) {
		t.Error("H.264 is never lost")
	}
	b2 := pick("the next connection", k, "", plain, 0, now)
	if b2.pieces == nil || k.next != nil {
		t.Error("it starts from what was ready")
	}
	b2.leave()

	there(computer(flv.HEVC))
	at, back := time.Now(), make(chan *begun, 1)
	go k.comeBack(ctx, back)
	select {
	case r := <-back:
		if r == nil || r.x != fine || time.Since(at) < settled || flv.Split(r.first[len(flv.Opening):])[0].Codec() != flv.HEVC {
			t.Errorf("it came back after %v", time.Since(at))
		}
		r.leave()
	case <-time.After(5 * time.Second):
		t.Error("it never goes back to HEVC")
	}

	k = &choice{x: fine}
	for n, want := range []*encoder{fine, fine, plain, fine, fine, plain} { // two refusals, and later two more
		if b := k.choose(ctx, plain, ""); b.x != want {
			t.Errorf("after %d refusals: %s", k.refused, b.x.q.codec())
		}
		if want == fine {
			k.on = fine
			k.ended(false)
		} else {
			time.Sleep(time.Duration(k.falls)*settled + now)
		}
		if n == 5 && (!k.never || k.back()) {
			t.Error("after four refusals it is enough")
		}
	}
	k.on = plain
	k.ended(true)
	pick("H.264 works there", k, "", plain, 0, now)
	k.ended(false)
	pick("H.264 does not last either: it was not the codec", k, "", fine, 0, now)
	gone, leave := context.WithCancel(ctx)
	leave()
	there(nil)
	if k = (&choice{x: fine}); k.choose(gone, plain, "").x != plain || k.falls != 0 {
		t.Error("a connection that is over before it begins says nothing about the computer")
	}
}

// A computer whose line is almost full can still go back to a newer codec: what it makes in H.264 in its place ends at once.
func TestInPlaceOf(t *testing.T) {
	q := Quality{Video: 4000, Codec: flv.AV1}
	f := &Far{FarHello: FarHello{Limit: 9000, Newer: map[string]string{flv.AV1: "av1_nvenc"}}, takes: map[uint32]Quality{1: q.plain(), 2: {Video: 4500}}}
	if !f.makesIt(q) || f.makesIt(Quality{Video: 4000}) || f.makesIt(Quality{Video: 100, Codec: flv.HEVC}) {
		t.Errorf("%v %v %v", f.makesIt(q), f.makesIt(Quality{Video: 4000}), f.makesIt(Quality{Video: 100, Codec: flv.HEVC}))
	}
}
