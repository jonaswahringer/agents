package suite

import (
	"context"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/node"
)

// runNode is delta-flume's own node.
func runNode(ctx context.Context, d *desk, r node.Runner, folder string) error {
	return node.Run(ctx, node.Config{Server: d, Runner: r, PullRequests: d, Folder: folder, Capacity: 2, Every: 50 * time.Millisecond, Silence: node.Silence, Log: quiet})
}
