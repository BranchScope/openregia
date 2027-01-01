# far.py FILE: how far the second and the third browser are from the first, in windows of a second. Six channels, 44100 Hz.
import sys, numpy as np
x = np.fromfile(sys.argv[1], dtype='<i2').astype(float)
x = x[:len(x) // 6 * 6].reshape(-1, 6)
ears = [x[:, i * 2] + x[:, i * 2 + 1] for i in range(3)]
R, W, M = 44100, 2 * 44100, 1 << 18
def far(a, b):  # by cross-correlation with the spectrum made flat
    A, B = np.fft.rfft(a * np.hanning(len(a)), M), np.fft.rfft(b * np.hanning(len(b)), M)
    c = B * np.conj(A); c /= np.abs(c) + 1e-9 * np.abs(c).max() + 1e-9
    r = np.fft.irfft(c, M); k = int(np.argmax(r))
    return (k - M if k > M // 2 else k) / R * 1000, r.max() / (np.std(r) + 1e-12)
for j in (1, 2):
    l = []
    for s in range(0, len(x) - W, R):
        a, b = ears[0][s:s + W], ears[j][s:s + W]
        if min(a.std(), b.std()) < 30: l.append(None); continue
        ms, sure = far(a, b)
        l.append(ms if sure > 12 else None)
    g = np.array([v for v in l if v is not None])
    print('browser', j + 1, 'from browser 1:', 'nothing' if not len(g) else 'middle %.1f ms, 95%% within %.1f ms, most %.1f ms, of %d seconds of %d' % (np.median(g), np.percentile(np.abs(g), 95), np.abs(g).max(), len(g), len(l)))
    print('   ', ' '.join('-' if v is None else '%.1f' % v for v in l))
for j in range(3):  # clicks: a jump much larger than those around it
    e = ears[j]; d = np.abs(np.diff(e, 2)); big = d > 12 * (np.convolve(d, np.ones(2205) / 2205, 'same') + 60)
    quiet = np.abs(e[: len(e) // 441 * 441].reshape(-1, 441)).max(1) < 4
    print('browser', j + 1, 'jumps', int(big.sum()), 'silent hundredths', int(quiet.sum()), 'of', len(quiet))
