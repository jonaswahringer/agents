package push

import "context"

// Round lets a test look once, however long that takes.
func (p *Pusher) Round(ctx context.Context) error { return p.round(ctx) }
