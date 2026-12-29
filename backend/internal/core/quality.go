package core

import (
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// QualitySet is a ready-made choice: the bitrate of the main address and the three steps of the
// automatic quality (HLS), from the lowest to the highest.
type QualitySet struct {
	Main  int
	Steps [3]int
}

// QualitySets has the same sets the Audio page offers. New stations start with "best".
var QualitySets = map[string]QualitySet{
	"best":     {320, [3]int{64, 128, 320}},
	"balanced": {192, [3]int{48, 96, 192}},
	"light":    {128, [3]int{32, 64, 128}},
}

var plainQuality = regexp.MustCompile(`^(MP3|AAC\+?|Opus|Ogg Vorbis) \d+ kbps$`)

// ApplyQuality sets the main address and the automatic quality. The address, its intro and its
// other options do not change, and neither do the other addresses.
func ApplyQuality(tx *gorm.DB, station uint, q QualitySet) error {
	var m model.Mount
	err := tx.Where("station_id = ?", station).Order("is_default DESC, id").Limit(1).Find(&m).Error
	if err != nil {
		return err
	}
	if m.ID == 0 {
		m = model.Mount{StationID: station, Name: "radio.mp3", IsVisible: true}
	}
	if m.Format == "" || m.Format == "flac" && strings.HasSuffix(m.Name, ".mp3") {
		m.Format = "mp3"
	}
	if m.DisplayName == "" || plainQuality.MatchString(m.DisplayName) {
		m.DisplayName = ""
		if m.Format == "mp3" {
			m.DisplayName = fmt.Sprintf("MP3 %d kbps", q.Main)
		}
	}
	m.IsDefault, m.Bitrate = true, q.Main
	if err := tx.Save(&m).Error; err != nil {
		return err
	}
	if err := tx.Where("station_id = ?", station).Delete(&model.HlsStream{}).Error; err != nil {
		return err
	}
	for i, name := range []string{"aac_low", "aac_medium", "aac_high"} {
		if err := tx.Create(&model.HlsStream{StationID: station, Name: name, Format: "aac", Bitrate: q.Steps[i]}).Error; err != nil {
			return err
		}
	}
	return nil
}
