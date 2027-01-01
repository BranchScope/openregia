package model

// What an encoder refuses stops the program that makes the whole station, not only that address: so a bitrate always becomes one that
// its format has.

var mp3Rates = []int{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320} // the only ones an MP3 at 44,100 Hz can have

// Bitrate is the closest one that a format can have, for a stereo sound.
func Bitrate(format string, kbps int) int {
	kbps = max(16, min(kbps, 320))
	switch format {
	case "mp3":
		best := mp3Rates[0]
		for _, r := range mp3Rates {
			if abs(r-kbps) <= abs(best-kbps) {
				best = r
			}
		}
		return best
	case "ogg":
		return max(kbps, 48)
	case "aacplus":
		return min(kbps, 128)
	}
	return kbps
}

func abs(n int) int { return max(n, -n) }
