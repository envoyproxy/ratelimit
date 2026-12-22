package limiter

// SlidingWindow counts the previous window's hits against the limit, weighted
// by the share of that window the sliding window still overlaps.
type SlidingWindow struct {
	Limit uint64
	// PreviousKey is the previous window's cache key; the cache sets PreviousHits from it.
	PreviousKey  string
	PreviousHits uint64
	// Seconds since the current window started, and its length.
	Elapsed int64
	Length  int64
	// ExpirationSeconds keeps the counter until the end of the next window.
	ExpirationSeconds int64
}

// carried caps PreviousHits at Limit: a fixed window or a lowered limit may have inflated it.
func (w *SlidingWindow) carried(elapsed int64) uint64 {
	if elapsed >= w.Length {
		return 0
	}
	return min(w.PreviousHits, w.Limit) * uint64(w.Length-elapsed) / uint64(w.Length)
}

// Carried returns the previous window's hits that still count. Nil (a fixed window) carries none.
func (w *SlidingWindow) Carried() uint64 {
	if w == nil {
		return 0
	}
	return w.carried(w.Elapsed)
}

// SecondsUntilRoom returns the seconds until one more hit fits.
func (w *SlidingWindow) SecondsUntilRoom(current uint64) int64 {
	if current >= w.Limit {
		// The next window carries the whole limit at its start, and one hit less a second later.
		return max(w.Length-w.Elapsed, 0) + 1
	}
	// carried() never grows with elapsed: binary search the first second with room.
	room := w.Limit - current - 1
	lo, hi := w.Elapsed+1, w.Length
	for lo < hi {
		mid := lo + (hi-lo)/2
		if w.carried(mid) <= room {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return max(lo-w.Elapsed, 1)
}
