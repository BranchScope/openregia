let samples = new Float32Array(2048)

/** The loudest moment of what an analyser has just heard, from 0 to 1. */
export function loudest(m: AnalyserNode): number {
  if (samples.length !== m.fftSize) samples = new Float32Array(m.fftSize)
  m.getFloatTimeDomainData(samples)
  let top = 0
  for (const x of samples) top = Math.max(top, Math.abs(x))
  return Math.min(1, top)
}
