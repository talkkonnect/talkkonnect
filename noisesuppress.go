/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 */

package talkkonnect

import (
	"math"
	"math/cmplx"

	"github.com/talkkonnect/gumble/gumble"
)

// Noise suppression for the microphone: a spectral Wiener filter (decision directed) with
// a noise estimate that follows the quietest level heard in each frequency bin. Steady
// noise such as fans, engines, mains hum and hiss is reduced; other voices are not.
// It is plain Go so that it needs no library on the device. It delays the audio by 10 ms.

const (
	nsHop    = gumble.AudioDefaultFrameSize // 10 ms at 48 kHz
	nsWindow = 2 * nsHop
	nsFFT    = 1024
	nsBins   = nsFFT/2 + 1

	nsDefaultReductionDB = 15.0
	nsPowerSmoothing     = 0.8  // of the power that the minimum is searched in
	nsNoiseSmoothing     = 0.95 // of the noise estimate, 200 ms
	nsSpeechRatio        = 5.0  // a bin this far above its minimum is speech
	nsMinimumFrames      = 80   // the minimum is that of the last one to two of these
	nsPriorSmoothing     = 0.98
)

var (
	nsWindowShape [nsWindow]float64
	nsTwiddle     [nsFFT / 2]complex128
)

func init() {
	for i := range nsWindowShape {
		// square root of a Hann window: applied twice, the overlapping halves add up to one
		nsWindowShape[i] = math.Sin(math.Pi * (float64(i) + 0.5) / nsWindow)
	}
	for i := range nsTwiddle {
		nsTwiddle[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/nsFFT)
	}
}

type noiseSuppressor struct {
	input   [nsHop]float64 // the previous frame
	overlap [nsHop]float64 // of the output, still to be completed
	work    [nsFFT]complex128

	frames     int
	power      [nsBins]float64 // smoothed
	minimum    [nsBins]float64
	minimumNew [nsBins]float64
	noise      [nsBins]float64
	clean      [nsBins]float64 // power of the previous output
}

// restart forgets the audio but not the noise estimate, for a new transmission.
func (n *noiseSuppressor) restart() {
	n.input, n.overlap, n.clean = [nsHop]float64{}, [nsHop]float64{}, [nsBins]float64{}
}

// process replaces frame, whose length is a multiple of 10 ms.
func (n *noiseSuppressor) process(frame []int16, reductionDB float64) {
	for len(frame) >= nsHop {
		n.hop(frame[:nsHop], dbToLinear(-math.Abs(reductionDB)))
		frame = frame[nsHop:]
	}
}

func (n *noiseSuppressor) hop(frame []int16, floor float64) {
	n.work = [nsFFT]complex128{}
	for i, sample := range frame {
		n.work[i] = complex(n.input[i]*nsWindowShape[i], 0)
		n.work[nsHop+i] = complex(float64(sample)*nsWindowShape[nsHop+i], 0)
		n.input[i] = float64(sample)
	}
	fft(&n.work)

	newMinimum := n.frames%nsMinimumFrames == 0
	for k := 0; k < nsBins; k++ {
		power := real(n.work[k])*real(n.work[k]) + imag(n.work[k])*imag(n.work[k]) + 1e-3
		n.trackNoise(k, power, newMinimum)

		posterior := power / n.noise[k]
		prior := nsPriorSmoothing*n.clean[k]/n.noise[k] + (1-nsPriorSmoothing)*math.Max(posterior-1, 0)
		gain := math.Max(prior/(1+prior), floor)
		n.clean[k] = gain * gain * power

		n.work[k] *= complex(gain, 0)
		if k > 0 && k < nsFFT/2 {
			n.work[nsFFT-k] = cmplx.Conj(n.work[k])
		}
	}
	n.frames++

	// The inverse transform of a spectrum with this symmetry is the forward one, reversed.
	fft(&n.work)
	at := func(i int) float64 { return real(n.work[(nsFFT-i)%nsFFT]) / nsFFT * nsWindowShape[i] }
	for i := range frame {
		frame[i] = clampInt16(n.overlap[i] + at(i))
		n.overlap[i] = at(nsHop + i)
	}
}

func (n *noiseSuppressor) trackNoise(k int, power float64, newMinimum bool) {
	if n.frames == 0 {
		n.power[k], n.minimum[k], n.minimumNew[k], n.noise[k] = power, power, power, power
		return
	}
	n.power[k] = nsPowerSmoothing*n.power[k] + (1-nsPowerSmoothing)*power
	if newMinimum {
		n.minimum[k] = math.Min(n.minimumNew[k], n.power[k])
		n.minimumNew[k] = n.power[k]
	} else {
		n.minimum[k] = math.Min(n.minimum[k], n.power[k])
		n.minimumNew[k] = math.Min(n.minimumNew[k], n.power[k])
	}
	if n.power[k] < nsSpeechRatio*n.minimum[k] {
		n.noise[k] = nsNoiseSmoothing*n.noise[k] + (1-nsNoiseSmoothing)*power
	}
}

func clampInt16(v float64) int16 {
	return int16(math.Max(-32768, math.Min(32767, math.Round(v))))
}

func fft(x *[nsFFT]complex128) {
	for i, j := 1, 0; i < nsFFT; i++ {
		bit := nsFFT >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= nsFFT; size *= 2 {
		half, step := size/2, nsFFT/size
		for start := 0; start < nsFFT; start += size {
			for i := 0; i < half; i++ {
				a, b := x[start+i], x[start+i+half]*nsTwiddle[i*step]
				x[start+i], x[start+i+half] = a+b, a-b
			}
		}
	}
}
