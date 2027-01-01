// Command caller speaks WebRTC for the live tests, which are written in Python.
//
//	caller whip URL KEY FILM.h264 SOUND.ogg SECONDS
//	caller road              an offer and its answer, a line each; then it says "up", sends what it reads (base64, or JSON as it is) and writes what it hears
//	caller talk SOUND.ogg    it writes an offer, reads the answer, says "up", and speaks when it reads another line
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pion/webrtc/v4/pkg/media/h264reader"
	"github.com/pion/webrtc/v4/pkg/media/oggreader"
)

func main() {
	log.SetFlags(0)
	a := os.Args[1:]
	if len(a) == 1 && a[0] == "road" {
		if err := road(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(a) == 2 && a[0] == "talk" {
		if err := talk(a[1]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(a) < 6 || a[0] != "whip" {
		log.Fatal("whip URL KEY FILM.h264 SOUND.ogg SECONDS")
	}
	n, _ := strconv.Atoi(a[5])
	if err := whip(a[1], a[2], a[3], a[4], time.Duration(n)*time.Second); err != nil {
		log.Fatal(err)
	}
}

func track(mime string) *webrtc.TrackLocalStaticSample {
	t, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: mime}, strings.ToLower(mime[:5]), "caller")
	if err != nil {
		log.Fatal(err)
	}
	return t
}

func road() error {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	defer pc.Close()
	d, err := pc.CreateDataChannel("road", nil)
	if err != nil {
		return err
	}
	up := make(chan struct{})
	d.OnOpen(func() { fmt.Println("up"); close(up) })
	d.OnMessage(func(m webrtc.DataChannelMessage) { fmt.Println(string(m.Data)) })
	o, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(o); err != nil {
		return err
	}
	<-ready
	b, _ := json.Marshal(pc.LocalDescription().SDP)
	fmt.Println(string(b))
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil {
		return err
	}
	var sdp string
	if err := json.Unmarshal([]byte(line), &sdp); err != nil {
		return err
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		return err
	}
	<-up
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return nil
		}
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "{") {
			_ = d.SendText(line)
		} else if b, err := base64.StdEncoding.DecodeString(line); err == nil {
			_ = d.Send(b)
		}
	}
}

func whip(url, key, film, sound string, d time.Duration) error {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	defer pc.Close()
	v, a := track(webrtc.MimeTypeH264), track(webrtc.MimeTypeOpus)
	up := make(chan struct{})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		fmt.Println("state", s)
		if s == webrtc.PeerConnectionStateConnected {
			close(up)
		}
	})
	for _, t := range []*webrtc.TrackLocalStaticSample{a, v} {
		if _, err := pc.AddTransceiverFromTrack(t, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}); err != nil {
			return err
		}
	}
	o, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(o); err != nil {
		return err
	}
	<-ready
	q, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(pc.LocalDescription().SDP))
	q.Header.Set("Authorization", "Bearer "+key)
	q.Header.Set("Content-Type", "application/sdp")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return err
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusCreated {
		return fmt.Errorf("%s: %s", r.Status, b)
	}
	fmt.Println(string(b))
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(b)}); err != nil {
		return err
	}
	select {
	case <-up:
	case <-time.After(15 * time.Second):
		return errors.New("no connection")
	}
	end := time.Now().Add(d)
	go play(v, a, film, sound)
	time.Sleep(time.Until(end))
	where, _ := r.Request.URL.Parse(r.Header.Get("Location"))
	q, _ = http.NewRequest(http.MethodDelete, where.String(), nil)
	if r, err = http.DefaultClient.Do(q); err == nil {
		fmt.Println("bye", r.StatusCode)
	}
	return err
}

// talk is somebody with a microphone, in the room of a show.
func talk(sound string) error {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	defer pc.Close()
	up := make(chan struct{})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected {
			close(up)
		}
	})
	a := track(webrtc.MimeTypeOpus)
	if _, err := pc.AddTransceiverFromTrack(a, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}); err != nil {
		return err
	}
	o, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(o); err != nil {
		return err
	}
	<-ready
	_ = json.NewEncoder(os.Stdout).Encode(pc.LocalDescription().SDP)
	in := json.NewDecoder(os.Stdin)
	var answer, now string
	if err := in.Decode(&answer); err != nil {
		return err
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		return err
	}
	select {
	case <-up:
	case <-time.After(15 * time.Second):
		return errors.New("no connection")
	}
	fmt.Println("up")
	if err := in.Decode(&now); err != nil {
		return err
	}
	speak(a, sound, time.Now())
	_, _ = io.Copy(io.Discard, os.Stdin)
	return nil
}

// speak sends a file at its own pace.
func speak(a *webrtc.TrackLocalStaticSample, sound string, begin time.Time) {
	f, err := os.Open(sound)
	if err != nil {
		log.Fatal(err)
	}
	o, _, err := oggreader.NewWith(f)
	if err != nil {
		log.Fatal(err)
	}
	var last uint64
	at := time.Duration(0)
	for {
		b, h, err := o.ParseNextPage()
		if err != nil {
			return
		}
		n := time.Duration(h.GranulePosition-last) * time.Second / 48000
		if last = h.GranulePosition; n <= 0 || n > time.Second {
			continue
		}
		_ = a.WriteSample(media.Sample{Data: b, Duration: n})
		at += n
		time.Sleep(time.Until(begin.Add(at)))
	}
}

// play sends the two together, at their own pace.
func play(v, a *webrtc.TrackLocalStaticSample, film, sound string) {
	begin := time.Now()
	go speak(a, sound, begin)
	f, err := os.Open(film)
	if err != nil {
		log.Fatal(err)
	}
	h, err := h264reader.NewReader(f)
	if err != nil {
		log.Fatal(err)
	}
	const step = time.Second / 30
	for i := 1; ; {
		x, err := h.NextNAL()
		if err != nil {
			return
		}
		picture := x.UnitType == h264reader.NalUnitTypeCodedSliceIdr || x.UnitType == h264reader.NalUnitTypeCodedSliceNonIdr
		n := time.Duration(0)
		if picture {
			n = step
		}
		_ = v.WriteSample(media.Sample{Data: x.Data, Duration: n})
		if picture {
			time.Sleep(time.Until(begin.Add(time.Duration(i) * step)))
			i++
		}
	}
}
