//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"image"
	"time"

	"github.com/egoist/mygo/ui"
)

// timedSample is a decoded picture Media Foundation still holds.
type timedSample struct {
	sample  uintptr // an IMFSample
	at, dur time.Duration
	// newFormat is the first sample of another size or layout: what came
	// before it can no longer be read.
	newFormat bool
}

// sampleQueue gives each picture the time until the next one starts. The
// duration a sample states is not that: in an HEVC file with 16 pictures
// between its P pictures, each P picture stated the 640 ms to the next P
// picture though 15 others came between, and every 0.6 s of video stood
// still for as long again (#1441).
type sampleQueue struct {
	read    func() (timedSample, error)
	picture func(timedSample) (image.Image, error) // releases it; nil for one that cannot be read
	release func(timedSample)

	ready []timedSample
	err   error // what follows ready
}

// fill reads until n samples are ready or none follows.
func (q *sampleQueue) fill(n int) {
	for len(q.ready) < n && q.err == nil {
		s, err := q.read()
		if err != nil {
			q.err = err
			return
		}
		if s.newFormat {
			q.drop()
		}
		q.ready = append(q.ready, s)
	}
}

func (q *sampleQueue) drop() {
	for _, s := range q.ready {
		q.release(s)
	}
	q.ready = nil
}

// reset forgets what was read, before the reader moves or closes.
func (q *sampleQueue) reset() {
	q.drop()
	q.err = nil
}

// seek passes over the pictures before the one showing at at, the last one
// where the track ends sooner (its sound may be longer), and returns its start.
func (q *sampleQueue) seek(at time.Duration) (time.Duration, error) {
	for q.fill(2); len(q.ready) == 2 && q.ready[1].at <= at; q.fill(2) {
		q.release(q.ready[0])
		q.ready = q.ready[1:]
	}
	if len(q.ready) == 0 {
		return 0, q.err
	}
	return q.ready[0].at, nil
}

func (q *sampleQueue) next() (ui.VideoFrame, error) {
	for {
		q.fill(1)
		if len(q.ready) == 0 {
			return ui.VideoFrame{}, q.err
		}
		s := q.ready[0]
		q.ready = q.ready[1:]
		// Before the next sample is read, which may change the format.
		img, err := q.picture(s)
		if err != nil {
			return ui.VideoFrame{}, err
		}
		if img == nil {
			continue
		}
		q.fill(1)
		if len(q.ready) > 0 && q.ready[0].at > s.at {
			s.dur = q.ready[0].at - s.at
		}
		return ui.VideoFrame{Image: img, Duration: s.dur}, nil
	}
}
