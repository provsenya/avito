package positions

import "time"

type Ticker struct{ *time.Ticker }

func NewTicker(period time.Duration) *Ticker { return &Ticker{time.NewTicker(period)} }
func (t *Ticker) Ticks() <-chan time.Time    { return t.C }

type Clock struct{}

func (Clock) Now() time.Time { return time.Now() }
