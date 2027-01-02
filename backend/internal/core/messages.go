package core

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// MessageSeconds is how long a listener can talk.
const MessageSeconds = 60

// MessagePath is where the voice of a listener is.
func (a *App) MessagePath(id uint) string { return a.Path("messages", utoa(id)+".mp3") }

// VoiceMessage keeps what a listener recorded: always in the same format, at the volume of the other voices, and no longer
// than allowed. What a browser sends is never kept as it is.
func (a *App) VoiceMessage(ctx context.Context, m *model.StudioMessage, sent string) error {
	a.converting.Lock() // one at a time: the music comes first
	defer a.converting.Unlock()
	if err := os.MkdirAll(a.Path("messages"), 0o755); err != nil {
		return err
	}
	tmp := a.Path("tmp", Token(10)+".mp3")
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	args := slices.Concat([]string{"-n", "10", "ffmpeg", "-y", "-v", "error"}, audio.In(sent), []string{"-map", "0:a:0", "-t", utoa(MessageSeconds + 2), "-af", "highpass=f=80,loudnorm=I=-16:TP=-1.5:LRA=11",
		"-ac", "1", "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "96k", "-map_metadata", "-1", tmp})
	if out, err := exec.CommandContext(ctx, "nice", args...).CombinedOutput(); err != nil {
		slog.Info("voice message refused", "error", err, "said", short(string(out), 200))
		return i18n.Err("the_recording_cant_be_read")
	}
	i, err := audio.Probe(tmp)
	if err != nil || i.Duration < 0.7 {
		return i18n.Err("record_something_first")
	}
	m.Length = math.Round(i.Duration*10) / 10
	able, _, _ := a.Hears()
	st := a.Engine(m.StationID).Station()
	m.Writing = able && st.TranscribeMessages
	if err := a.DB.Create(m).Error; err != nil {
		return err
	}
	if err := os.Rename(tmp, a.MessagePath(m.ID)); err != nil {
		a.DB.Delete(m)
		return err
	}
	if m.Writing {
		go a.writeDown(*m)
	}
	return nil
}

// writeDown adds the words of a voice message, once they are ready.
func (a *App) writeDown(m model.StudioMessage) {
	defer caught("messages")
	defer a.clips.mine()()
	_, fast, precise := a.Hears()
	words := ""
	t, err := a.words(a.ctx, a.MessagePath(m.ID), nil, precise == 0 && fast != 0, func(string, float64) {}, nil)
	if err != nil {
		slog.Warn("voice message not written down", "message", m.ID, "error", err)
	} else {
		for _, p := range t.Phrases {
			words += " " + p.Text
		}
	}
	m.Text, m.Writing = short(strings.Join(strings.Fields(words), " "), 1500), false
	a.DB.Model(&model.StudioMessage{}).Where("id = ?", m.ID).Updates(map[string]any{"text": m.Text, "writing": false})
	a.Bus.Publish(m.StationID, "message", &m, false)
	a.tellMessage(&m)
}

// tellMessage passes a message on to who follows the studio on Telegram.
func (a *App) tellMessage(m *model.StudioMessage) {
	icon, text := "💬 ", m.Text
	if m.Length > 0 {
		icon = "🎙 "
		text = strings.TrimSpace(clockOf(m.Length) + "  " + m.Text)
	}
	a.Tell(m.StationID, "studio", func(string) string { return icon + cmp.Or(m.Name, "?") + ": " + text })
}

func clockOf(s float64) string {
	n := int(math.Round(s))
	return utoa(uint(n/60)) + ":" + time.Unix(int64(n), 0).UTC().Format("05")
}

// NewMessage tells the studio that somebody wrote or talked.
func (a *App) NewMessage(m *model.StudioMessage) {
	a.Bus.Publish(m.StationID, "message", m, false)
	if !m.Writing {
		a.tellMessage(m)
	}
}

// AirMessage puts the voice of a listener on air, right away or after the track.
func (e *Engine) AirMessage(m *model.StudioMessage, now bool) error {
	if m.Length <= 0 {
		return i18n.Err("this_message_has_no_voice")
	}
	q := &model.QueueItem{MessageID: &m.ID, Title: e.app.T("voice_message_of_name", "name", cmp.Or(m.Name, e.app.T("a_listener"))), Duration: m.Length, IsJingle: true, Log: []string{i18n.Note("chosen_by_hand_next_track")}}
	if now {
		q.Log = []string{i18n.Note("chosen_by_hand_right_away")}
	}
	if err := e.PlayFirst([]*model.QueueItem{q}, now && !e.isLive()); err != nil {
		return err
	}
	e.app.Aired(m)
	return nil
}

// Aired takes note that a message was on air.
func (a *App) Aired(m *model.StudioMessage) {
	t := time.Now()
	m.AiredAt = &t
	a.DB.Model(&model.StudioMessage{}).Where("id = ?", m.ID).Update("aired_at", t)
}

// DropMessage deletes a message with its recording.
func (a *App) DropMessage(m *model.StudioMessage) {
	if m.Length > 0 {
		_ = os.Remove(a.MessagePath(m.ID))
	}
	a.DB.Delete(m)
}

// cleanMessages deletes the old ones, and the recordings left without their message.
func (a *App) cleanMessages(before time.Time) {
	var old []model.StudioMessage
	a.DB.Where("created_at < ?", before).Find(&old)
	for i := range old {
		a.DropMessage(&old[i])
	}
	files, _ := filepath.Glob(a.Path("messages", "*.mp3"))
	for _, f := range files {
		var n int64
		id := strings.TrimSuffix(filepath.Base(f), ".mp3")
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > time.Hour && a.DB.Model(&model.StudioMessage{}).Where("id = ?", id).Count(&n).Error == nil && n == 0 {
			_ = os.Remove(f)
		}
	}
	a.DB.Model(&model.StudioMessage{}).Where("writing AND created_at < ?", time.Now().Add(-6*time.Hour)).Update("writing", false) // a restart interrupted it
}

// ---------------------------------------------------------------- what is said between the tracks

func spoken(q *model.QueueItem) bool {
	return q.AnnounceID != nil || q.MessageID != nil || q.NewscastID != nil || q.Host || q.Says != nil
}

// said prepares the sound of an item of the queue made of words.
func (e *Engine) said(q *model.QueueItem) (*model.Media, string, error) {
	switch {
	case q.Host:
		return e.hostBreak(q)
	case q.Says != nil:
		return e.says(q)
	case q.NewscastID != nil:
		return e.newscast(*q.NewscastID)
	case q.MessageID != nil:
		file := e.app.MessagePath(*q.MessageID)
		if _, err := os.Stat(file); err != nil {
			return nil, "", errors.New("the message was deleted")
		}
		m, _ := e.voiceFile(file)
		return m, file, nil
	}
	return e.announcement(q)
}

// voiceFile measures a spoken file like a track, so that it plays at the right volume.
func (e *Engine) voiceFile(file string) (m *model.Media, said float64) {
	m = &model.Media{}
	if i, err := audio.Probe(file); err == nil {
		m.Length = i.Duration
	}
	said = m.Length
	if x, err := audio.Analyze(context.Background(), file, m.Length); err == nil {
		m.Loudness, m.TruePeak = &x.Loudness, &x.TruePeak
		said = x.CueOut
	}
	return
}
