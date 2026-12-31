// aac turns plain sound into AAC while it arrives: for the live video, and for the addresses encoded when somebody listens.
//
//   aac <samples per second> <kbps> [<samples per second of the result> [plus]]
//
// It reads 16 bit stereo from its input, and writes ADTS to its output. "plus" is AAC+, made for few bits: half of the
// spectrum is written, and the rest is described.
//
// It does what "ffmpeg -c:a aac" does, with the encoder that Fraunhofer wrote for Android: the result is closer to the
// original, and at 320 kbps it takes a fifth of the processor. It is a program of its own because of the license of the
// library, which is not the one of OpenRegia, and because the ffmpeg of Debian comes without it.
#include <fdk-aac/aacenc_lib.h>
#include <math.h>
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

// The sample rate changes with the usual filter: every new sample is made of the TAPS around its place, and there are
// only so many places where it can fall between two of them (147, from 48000 to 44100).
#define TAPS 64
#define CHUNK 480

static struct {
	int up, down;     // every "down" samples that come in, "up" go out
	float *weights;   // TAPS for each place
	int place, first; // of the next sample: between which two it falls, and where its TAPS begin
	int have;
	float sound[TAPS + CHUNK][CHANNELS];
} mix;

static double bessel(double x) {
	double sum = 1, part = 1;
	for (int i = 1; i < 40; i++) sum += part *= (x / 2 / i) * (x / 2 / i);
	return sum;
}

static void prepare(int from, int to) {
	int a = from, b = to;
	while (b) { int c = a % b; a = b; b = c; }
	mix.up = to / a;
	mix.down = from / a;
	mix.weights = malloc(sizeof(float) * TAPS * (size_t)mix.up);
	if (!mix.weights) die("no memory");
	double cut = to < from ? (double)to / from : 1; // nothing above what the new rate can hold
	for (int p = 0; p < mix.up; p++) {
		double sum = 0, w[TAPS];
		for (int i = 0; i < TAPS; i++) {
			double x = i - (TAPS / 2 - 1) - (double)p / mix.up, edge = x / (TAPS / 2);
			w[i] = (x == 0 ? 1 : sin(M_PI * x * cut) / (M_PI * x * cut)) * (fabs(edge) < 1 ? bessel(8 * sqrt(1 - edge * edge)) : 1);
			sum += w[i];
		}
		for (int i = 0; i < TAPS; i++) mix.weights[p * TAPS + i] = (float)(w[i] / sum);
	}
	mix.have = TAPS / 2 - 1; // silence before the beginning, so that nothing arrives later than it did
}

// next fills "pcm" with sound at the new rate. It returns 0 when the sound is over.
static int next(INT_PCM *pcm, int samples) {
	for (int n = 0; n < samples; n += CHANNELS) {
		if (mix.first + TAPS > mix.have) {
			INT_PCM in[CHUNK * CHANNELS];
			if (!fill((char *)in, sizeof in)) return 0;
			int left = mix.have - mix.first;
			for (int i = 0; i < left; i++)
				for (int c = 0; c < CHANNELS; c++) mix.sound[i][c] = mix.sound[mix.first + i][c];
			for (int i = 0; i < CHUNK; i++)
				for (int c = 0; c < CHANNELS; c++) mix.sound[left + i][c] = in[i * CHANNELS + c];
			mix.first = 0;
			mix.have = left + CHUNK;
		}
		const float *w = mix.weights + mix.place * TAPS;
		for (int c = 0; c < CHANNELS; c++) {
			float v = 0;
			for (int i = 0; i < TAPS; i++) v += w[i] * mix.sound[mix.first + i][c];
			pcm[n + c] = (INT_PCM)lrintf(fminf(fmaxf(v, -32768), 32767));
		}
		mix.place += mix.down;
		mix.first += mix.place / mix.up;
		mix.place %= mix.up;
	}
	return 1;
}

int main(int argc, char **argv) {
	if (argc < 3 || argc > 5) die("say how many samples per second, and how many kbps");
	UINT from = (UINT)atoi(argv[1]), kbps = (UINT)atoi(argv[2]), rate = argc > 3 ? (UINT)atoi(argv[3]) : from;
	if (from < 8000 || rate < 8000) die("these settings are not possible");
	int plus = argc > 4;
	if (rate != from) prepare((int)from, (int)rate);

	HANDLE_AACENCODER enc;
	if (aacEncOpen(&enc, 0, CHANNELS) != AACENC_OK) die("the encoder does not start");
	// Left alone, the library throws away everything above 17 kHz, however many bits it may use.
	UINT highest = plus ? 0 : kbps >= 256 ? 20000 : kbps >= 160 ? 19000 : 0;
	struct { AACENC_PARAM what; UINT value; } settings[] = {
		{AACENC_AOT, plus ? 5 : 2}, {AACENC_SAMPLERATE, rate}, {AACENC_CHANNELMODE, MODE_2}, {AACENC_CHANNELORDER, 1},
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
	while (rate == from ? fill((char *)pcm, (size_t)samples * sizeof *pcm) : next(pcm, samples)) {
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
