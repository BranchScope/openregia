package video

import (
	"bytes"
	"image"
	"image/color"
	"sync"
	"time"
)

// packed is a picture as it came, in JPEG or PNG: open it takes from ten to thirty times as much, and the covers of the last tracks are
// all kept (see There). It is opened when a scene is laid out, and closed again when no other scene asks for it.
type packed struct {
	file  []byte
	model color.Model
	size  image.Rectangle

	mu   sync.Mutex
	open image.Image
	used time.Time
	shut *time.Timer
}

const stays = 20 * time.Second // open: a comment or a vote may lay the scene out again

// pack takes a picture that can be read.
func pack(file []byte) (*packed, bool) {
	if c, _, err := image.DecodeConfig(bytes.NewReader(file)); err != nil || c.Width*c.Height > 60e6 {
		return nil, false
	}
	p := &packed{file: bytes.Clone(file)}
	m := p.opened()
	if m == nil {
		return nil, false
	}
	p.model, p.size = m.ColorModel(), m.Bounds()
	return p, true
}

func (p *packed) opened() image.Image {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open == nil {
		m, _, err := image.Decode(bytes.NewReader(p.file))
		if err != nil {
			return nil
		}
		p.open = m
	}
	p.used = time.Now()
	if p.shut == nil {
		p.shut = time.AfterFunc(stays, p.close)
	}
	return p.open
}

func (p *packed) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if left := stays - time.Since(p.used); left > 0 {
		p.shut.Reset(left)
		return
	}
	p.open, p.shut = nil, nil
	Spare()
}

func (p *packed) ColorModel() color.Model { return p.model }
func (p *packed) Bounds() image.Rectangle { return p.size }
func (p *packed) At(x, y int) color.Color { return p.opened().At(x, y) }

// opened gives the picture that is inside, for who reads all of it.
func opened(m image.Image) image.Image {
	if p, ok := m.(*packed); ok {
		return p.opened()
	}
	return m
}
