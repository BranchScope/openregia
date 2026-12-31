package audio

// ffmpeg opens hundreds of kinds of files, whatever their name says, and some are only lists of other files to read: of this
// computer too, or of another. What people upload is opened only as what it should be.
const (
	sounds   = "mp3,aac,mov,ogg,flac,wav,w64,aiff,asf,wv,mpc,mpc8,ape,matroska,caf,tak,tta,dsf,ac3,eac3,dts,amr,au,avi,flv,mpeg,mpegts,loas"
	pictures = "image2,jpeg_pipe,mjpeg,png_pipe,apng,webp_pipe,gif,gif_pipe,bmp_pipe,tiff_pipe,jpegxl_pipe,mov"
	pixels   = "120000000" // a small file can unfold into a picture that fills the memory
)

// In opens a file with sound or video.
func In(p string) []string {
	return []string{"-format_whitelist", sounds, "-protocol_whitelist", "file", "-max_pixels", pixels, "-i", arg(p)}
}

// InFrom opens a video that a program on this same computer hands out.
func InFrom(address string) []string {
	return []string{"-format_whitelist", sounds, "-protocol_whitelist", "http,tcp", "-max_pixels", pixels, "-i", address}
}

// Pipe opens what a browser is sending, a piece at a time.
func Pipe() []string { return []string{"-format_whitelist", "matroska,mov,ogg,flv", "-i", "pipe:0"} }

func picture(p string) []string {
	return []string{"-format_whitelist", pictures, "-protocol_whitelist", "file", "-max_pixels", pixels, "-i", arg(p)}
}
