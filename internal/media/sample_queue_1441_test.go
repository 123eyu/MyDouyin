//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"image"
	"io"
	"testing"
	"time"
)

// newTestQueue reads samples as Media Foundation gives them; open is how
// many it holds.
func newTestQueue(samples []timedSample) (q *sampleQueue, open *int) {
	open = new(int)
	next := 0
	release := func(timedSample) { *open-- }
	q = &sampleQueue{
		read: func() (timedSample, error) {
			if next == len(samples) {
				return timedSample{}, io.EOF
			}
			s := samples[next]
			s.sample = uintptr(next)
			next++
			*open++
			return s, nil
		},
		picture: func(s timedSample) (image.Image, error) {
			release(s)
			return image.NewUniform(image.Black), nil
		},
		release: release,
	}
	return q, open
}

// episode1441 is a GOP of the reporter's file: a keyframe, nine groups of 16
// pictures and one of 5. The P picture that ends a group states the time to
// the next P picture.
func episode1441() []timedSample {
	const frame = 40 * time.Millisecond
	var out []timedSample
	add := func(dur time.Duration) {
		out = append(out, timedSample{at: time.Duration(len(out)) * frame, dur: dur})
	}
	add(frame)
	for group := range 10 {
		size, following := 16, 16
		switch group {
		case 8:
			following = 5
		case 9:
			size, following = 5, 1 // the next keyframe
		}
		for range size - 1 {
			add(frame)
		}
		add(time.Duration(following) * frame)
	}
	return out
}

func TestSourceReaderPictureTimes1441(t *testing.T) {
	t.Parallel()
	const frame = 40 * time.Millisecond
	samples := episode1441()
	var stated time.Duration
	for _, s := range samples {
		stated += s.dur
	}
	// What the reporter's log shows: 13.7 pictures a second, not 25.
	if len(samples) != 150 || stated != 10960*time.Millisecond {
		t.Fatalf("%d pictures stating %v", len(samples), stated)
	}
	q, open := newTestQueue(samples)
	for i := range samples {
		f, err := q.next()
		if err != nil || f.Duration != frame {
			t.Fatalf("picture %d shows %v, %v", i, f.Duration, err)
		}
	}
	if _, err := q.next(); err != io.EOF || *open != 0 {
		t.Fatalf("at the end: %v, %d samples held", err, *open)
	}
}

func TestSourceReaderSeek1441(t *testing.T) {
	t.Parallel()
	const frame = 40 * time.Millisecond
	samples := episode1441()
	last := samples[len(samples)-1].at
	for _, tc := range []struct{ at, want time.Duration }{
		{0, 0},
		{16 * frame, 16 * frame},
		{20*frame + 7*time.Millisecond, 20 * frame}, // under the 640 ms picture 16 states
		{last + time.Second, last},                  // the sound is longer
	} {
		q, open := newTestQueue(samples)
		got, err := q.seek(tc.at)
		if err != nil || got != tc.want {
			t.Errorf("seek %v: %v, %v; want %v", tc.at, got, err, tc.want)
		}
		if f, err := q.next(); err != nil || f.Duration != frame {
			t.Errorf("seek %v: then %v, %v", tc.at, f.Duration, err)
		}
		if q.reset(); *open != 0 {
			t.Errorf("seek %v: %d samples held", tc.at, *open)
		}
	}
}

// A sample of the format before cannot be read once the reader changed it.
func TestSourceReaderFormatChange1441(t *testing.T) {
	t.Parallel()
	samples := []timedSample{{dur: time.Second}, {at: time.Second, dur: time.Second, newFormat: true}}
	q, open := newTestQueue(samples)
	if at, err := q.seek(500 * time.Millisecond); err != nil || at != time.Second || *open != 1 {
		t.Fatalf("seek: %v, %v, %d samples held", at, err, *open)
	}
}
