// aac turns plain sound into AAC while it arrives: the sound of the live video.
//
//   aac <samples per second> <kbps>   reads 16 bit stereo from its input, writes ADTS to its output
//
// It does what "ffmpeg -c:a aac" does, with the encoder that Fraunhofer wrote for Android: the result is closer to the
// original, and at 320 kbps it takes a fifth of the processor. It is a program of its own because of the license of the
// library, which is not the one of OpenRegia, and because the ffmpeg of Debian comes without it.
#include <fdk-aac/aacenc_lib.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

#define CHANNELS 2

static void die(const char *what) {
	fprintf(stderr, "aac: %s\n", what);
	exit(1);
}

// fill reads until the buffer is full. It returns 0 when the sound is over.
static int fill(char *to, size_t size) {
	for (size_t got = 0; got < size;) {
		ssize_t n = read(0, to + got, size - got);
		if (n <= 0) return 0;
		got += (size_t)n;
	}
	return 1;
}

static int empty(const char *from, size_t size) {
	while (size > 0) {
		ssize_t n = write(1, from, size);
		if (n <= 0) return 0;
		from += n;
		size -= (size_t)n;
	}
	return 1;
}

int main(int argc, char **argv) {
	if (argc != 3) die("say how many samples per second, and how many kbps");
	UINT rate = (UINT)atoi(argv[1]), kbps = (UINT)atoi(argv[2]);

	HANDLE_AACENCODER enc;
	if (aacEncOpen(&enc, 0, CHANNELS) != AACENC_OK) die("the encoder does not start");
	// Left alone, the library throws away everything above 17 kHz, however many bits it may use.
	UINT highest = kbps >= 256 ? 20000 : kbps >= 160 ? 19000 : 0;
	struct { AACENC_PARAM what; UINT value; } settings[] = {
		{AACENC_AOT, 2}, {AACENC_SAMPLERATE, rate}, {AACENC_CHANNELMODE, MODE_2}, {AACENC_CHANNELORDER, 1},
		{AACENC_BITRATE, kbps * 1000}, {AACENC_TRANSMUX, TT_MP4_ADTS}, {AACENC_AFTERBURNER, 1}, {AACENC_BANDWIDTH, highest},
	};
	for (size_t i = 0; i < sizeof settings / sizeof *settings; i++)
		if (aacEncoder_SetParam(enc, settings[i].what, settings[i].value) != AACENC_OK) die("these settings are not possible");
	AACENC_InfoStruct info;
	if (aacEncEncode(enc, NULL, NULL, NULL, NULL) != AACENC_OK || aacEncInfo(enc, &info) != AACENC_OK) die("the encoder does not start");

	INT_PCM pcm[2048 * CHANNELS];
	UCHAR out[8192];
	int samples = (int)info.frameLength * CHANNELS;
	if ((size_t)samples > sizeof pcm / sizeof *pcm) die("frames too long");
	while (fill((char *)pcm, (size_t)samples * sizeof *pcm)) {
		void *in_at[] = {pcm}, *out_at[] = {out};
		INT in_is[] = {IN_AUDIO_DATA}, in_size[] = {samples * (INT)sizeof *pcm}, in_each[] = {sizeof *pcm};
		INT out_is[] = {OUT_BITSTREAM_DATA}, out_size[] = {sizeof out}, out_each[] = {1};
		AACENC_BufDesc in = {1, in_at, in_is, in_size, in_each}, to = {1, out_at, out_is, out_size, out_each};
		AACENC_InArgs give = {samples, 0};
		AACENC_OutArgs got = {0};
		if (aacEncEncode(enc, &in, &to, &give, &got) != AACENC_OK) die("this sound cannot be encoded");
		if (got.numOutBytes > 0 && !empty((char *)out, (size_t)got.numOutBytes)) return 0; // nobody listens any more
	}
	return 0;
}
